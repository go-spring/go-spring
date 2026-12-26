/*
 * Copyright 2025 The Go-Spring Authors.
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *      https://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

package StarterGateway

import (
	"context"
	"net/http"
	"net/url"
	"reflect"
	"sort"
	"strings"
	"sync"
	"sync/atomic"

	"go-spring.org/cloud/discovery"
	"go-spring.org/cloud/governance/capability/ratelimit"
	"go-spring.org/cloud/governance/dataplane/outbound"
	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	"go-spring.org/cloud/governance/dataplane/outbound/loadbalance"
	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
	"go-spring.org/cloud/security"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/netutil"
)

// FilterWrapper is the seam a bean-backed filter (lua, and jwt-auth's escape
// hatch) satisfies: any Wrap(next) middleware — e.g. this module's
// luafilter.Filter. An application exports such a bean as gateway.FilterWrapper
// with a name and references it by that name in a route's filter list (e.g.
// filters=lua(myFilter)). The gateway core depends on this one-method
// interface only, never on the filter behind it.
//
// jwt-auth(<name>) additionally accepts a security.TokenValidator bean under
// that name (what starter-oauth2-resourceserver or starter-luohua contribute),
// in which case the gateway builds the bearer authentication itself around it.
type FilterWrapper interface {
	Wrap(next http.Handler) http.Handler
}

// gatewayConfig binds the gateway's routing config under ${spring.gateway}.
// Routes is dynamic: any standard config refresh rebinds it, and the route table
// recompiles on the next request (see RouteTable.current).
type gatewayConfig struct {
	Routes     gs.Dync[map[string]RouteRaw] `value:"${routes:=}"`
	Resilience map[string]policyRaw         `value:"${resilience:=}"`
	Discovery  string                       `value:"${discovery:=}"`
	Tracing    TracingConfig                `value:"${tracing}"`
}

// TracingConfig toggles OTel tracing around proxy requests. On by default.
type TracingConfig struct {
	Enabled bool `value:"${enabled:=true}"`
}

// RouteTable holds the compiled routes and rebuilds them when the bound routes
// map changes. Matching reads a lock-free atomic snapshot; recompilation only
// happens when the underlying Dync map is swapped by a config refresh.
type RouteTable struct {
	ctx context.Context
	obs Observer

	// Cfg is bound from ${spring.gateway} by field injection after construction.
	// Its Routes field is a gs.Dync map, so a config refresh swaps the underlying
	// map and current() recompiles on the next request.
	Cfg gatewayConfig `value:"${spring.gateway}"`

	// serverAddr mirrors spring.gateway.server.addr (empty when unset) so Init
	// can warn about routes that will never be served — the server bean is
	// conditionally registered on that key (gateway.go).
	serverAddr string `value:"${spring.gateway.server.addr:=}"`

	// Wrappers holds bean-backed filters (jwt-auth, lua) collected by name. It is
	// populated by field injection after the constructor returns, so route
	// compilation must be deferred until warmup() runs (see GatewayServer.Run).
	Wrappers map[string]FilterWrapper `autowire:"?"`

	// Validators holds the process's security.TokenValidator beans by name
	// (contributed by starter-oauth2-resourceserver, starter-luohua, ...), so
	// jwt-auth(<name>) can protect a route with one without the starter that
	// built it knowing about the gateway. Injected alongside Wrappers.
	Validators map[string]security.TokenValidator `autowire:"?"`

	compiled atomic.Pointer[[]*Route]

	mu        sync.Mutex // guards recompilation and lastPtr
	lastPtr   uintptr    // identity of the last-compiled routes map
	discovery string     // default backend label (spring.gateway.discovery)

	// disc is the process's discovery directory, read off the runtime
	// once by newRouteTable. lb:// upstreams resolve their ${discovery} label
	// (or the gateway default above) against it at compile time; it never
	// changes across hot reloads.
	disc *discovery.Manager

	// execs pools resilience executors by policy name so routes sharing a policy
	// share breaker/limiter state. Rebuilt on each recompile.
	execs map[string]chain.Executor

	// ctr and lbMgr are the governance authorities the container injected. ctr is
	// the center itself — nil when governance is not linked, and nil-safe on the
	// method the table calls — and it hands out the per-route protection executors
	// already observed (the center composes the observe layer, so this package no
	// longer names observability). lbMgr is the authority each route's
	// endpoint-selection chain registers with for strategy + suspension.
	ctr   *outbound.Runtime
	lbMgr *loadbalance.Manager

	// factories are the limiter kinds the container contributed — the one path
	// that creates counters. scopes caches the counter bound to each
	// (kind, scope) pair with idle eviction, because a per-key budget is keyed
	// by route id (and the client IP, under key=ip).
	factories *ratelimit.Factory
	scopes    *scopeStore

	// chains caches the endpoint-selection chain per route id, so a recompile
	// REUSES the chain it built last time rather than replacing it. Registration
	// is permanent and one-service-one-chain (see loadbalance.Manager.Chain), so a
	// fresh chain per route-table edit would either strand the old registration
	// and pin a discarded chain, or fail as a duplicate.
	//
	// A route whose upstream changed (a new target or discovery backend) cannot
	// repoint its chain: the resolver is a different service and the label is
	// already registered, so the recompile fails fast and the operator must
	// restart (or use a new route id). Route edits are operator actions, not a hot
	// path.
	//
	// Governance changes to a route's SELECTION do not come through here: they
	// move the label, and the manager rebuilds the registered chain in place,
	// which the cached pointer follows (see loadbalance.Chain).
	chains map[string]chainEntry
}

// chainEntry is a cached chain plus the upstream identity it was built for, so a
// recompile can tell reuse from a changed target. Caller holds [RouteTable.mu].
type chainEntry struct {
	chain   *loadbalance.Chain
	disc    string
	service string
}

// newRouteTable builds the table. Config (Cfg) and bean-backed filters (Wrappers)
// are populated by field injection after the constructor returns, so route
// compilation is deferred to warmup() — called from GatewayServer.Run — where a
// bad initial config fails startup. The discovery directory comes off the center
// (see the center note below): it is the container's named Discovery backends,
// discovery directory (optional: an app with no backend bean gets an empty one,
// whose lookups miss, and any lb:// upstream then fails to compile with the
// label it could not resolve).
//
// center is the runtime bean — the sole injection point, which also
// carries the discovery directory; it is nil when governance is not imported
// (gs autowires a missing bean as nil) and its authorities are normalized here
// to fresh unarmed ones — a nil *Manager panics on its first method call, so
// doing it once at assembly keeps every other method free of nil branches, and
// an unarmed authority is exactly "governance off".
//
// The error is the load-balancing authority's: with no factory bean contributed
// to the fallback there is nothing to reject, but it is reported at startup
// rather than swallowed.
func newRouteTable(ctx *gs.ContextProvider, o Observer,
	runtime *outbound.Runtime, factories *ratelimit.Factory) (*RouteTable, error) {
	if factories == nil {
		return nil, errutil.Explain(nil, "gateway: route table requires a non-nil ratelimit.Factory")
	}
	lbMgr := runtime.LoadBalance
	if lbMgr == nil {
		// Zero config keeps suspension metrics off, so the manager never reads
		// the observer: nil is deliberate here.
		lbMgr = loadbalance.NewManager(loadbalance.NewFactory([]loadbalance.Provider{loadbalance.NewBuiltinProvider()}), nil, loadbalance.ManagerConfig{})
	}
	return &RouteTable{
		ctx:       ctx.Context,
		obs:       o,
		disc:      runtime.Directory,
		ctr:       runtime,
		lbMgr:     lbMgr,
		factories: factories,
		scopes:    newScopeStore(factories),
	}, nil
}

// limiterFor resolves a route's limiter kind to a scope-bound constructor. Every
// kind — the local algorithms as much as a shared store — is created by the
// container's factory; the gateway only caches the result per scope.
func (t *RouteTable) limiterFor(kind string) (routeLimiter, bool) {
	alg := string(kind)
	// Building one counter is how the route learns the kind is servable; it is
	// never charged, so release it before discarding it.
	if probe, err := t.factories.NewLimiter(alg, ""); err != nil {
		return routeLimiter{}, false
	} else {
		_ = probe.Close()
	}
	return routeLimiter{
		make: func(scope string) (ratelimit.Limiter, error) {
			return t.scopes.limiter(alg, scope)
		},
		validate: func(p ratelimit.Policy) error {
			return t.factories.Validate(alg, p)
		},
	}, true
}

// Init runs after field injection. It warns when routes are configured but the
// gateway server is not (spring.gateway.server.addr unset): the server bean is
// conditionally registered on that key, so such routes are never served — an
// easily missed misconfiguration that is otherwise silent.
func (t *RouteTable) Init() error {
	raw := t.Cfg.Routes.Value()
	if t.serverAddr != "" || len(raw) == 0 {
		return nil
	}
	ids := make([]string, 0, len(raw))
	for id := range raw {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	log.Warn(t.ctx, log.TagAppDef, "gateway: routes configured but spring.gateway.server.addr is not set, they will not be served",
		log.Int("routes", len(ids)),
		log.String("ids", strings.Join(ids, ", ")))
	return nil
}

// warmup compiles the initial route table. It runs after the Wrappers field has
// been injected, so bean-backed filters resolve; any error fails startup.
func (t *RouteTable) warmup() error {
	t.discovery = t.Cfg.Discovery
	return t.recompile(t.Cfg.Routes.Value())
}

// current returns the live compiled routes, recompiling first if a config
// refresh has swapped in a new routes map. The cheap fast path is a single
// atomic load plus a pointer compare; recompilation is rare (only on refresh).
func (t *RouteTable) current() []*Route {
	raw := t.Cfg.Routes.Value()
	if reflect.ValueOf(raw).Pointer() != atomic.LoadUintptr(&t.lastPtr) {
		if err := t.recompile(raw); err != nil {
			// Keep serving the previous table: a bad hot edit must never take the
			// gateway down. Surface it loudly via log + metric.
			t.obs.ReloadError(t.ctx)
			log.Error(t.ctx, log.TagAppDef, err, "gateway: route reload failed, keeping previous table")
			// Adopt the pointer so we do not retry the same broken map every request.
			atomic.StoreUintptr(&t.lastPtr, reflect.ValueOf(raw).Pointer())
		}
	}
	if p := t.compiled.Load(); p != nil {
		return *p
	}
	return nil
}

// Match returns the first route whose predicates all accept req, or nil.
func (t *RouteTable) Match(req *http.Request) *Route {
	for _, r := range t.current() {
		if r.match(req) {
			return r
		}
	}
	return nil
}

// recompile builds a fresh compiled route slice from raw and atomically swaps it
// in. On any error it leaves the current table untouched and returns the error.
// Routes are ordered by descending priority, ties broken by ascending id — the
// historical id-sorted order, which stays the documented default when priority
// is unset.
func (t *RouteTable) recompile(raw map[string]RouteRaw) error {
	t.mu.Lock()

	execs, err := t.buildExecutors()
	if err != nil {
		t.mu.Unlock()
		return err
	}

	type keyed struct {
		id   string
		prio int
	}
	keys := make([]keyed, 0, len(raw))
	for id, r := range raw {
		keys = append(keys, keyed{id: id, prio: r.Priority})
	}
	sort.SliceStable(keys, func(i, j int) bool {
		if keys[i].prio != keys[j].prio {
			return keys[i].prio > keys[j].prio
		}
		return keys[i].id < keys[j].id
	})

	routes := make([]*Route, 0, len(keys))
	for _, k := range keys {
		id := k.id
		rt, err := t.compileRoute(id, raw[id], execs)
		if err != nil {
			t.mu.Unlock()
			return errutil.Explain(err, "route %q", id)
		}
		routes = append(routes, rt)
	}

	t.compiled.Store(&routes)
	t.execs = execs
	atomic.StoreUintptr(&t.lastPtr, reflect.ValueOf(raw).Pointer())

	t.mu.Unlock()
	return nil
}

// buildExecutors turns each named resilience policy into an chain.Executor. Routes
// reference these by name so they share breaker state. Each executor comes from
// the INJECTED [resilience.Manager] under "gateway:<name>", so gateway's
// per-route protection is governed centrally and hot-reloaded in place: the
// manager owns the label's policy, the driver and the refresh subscription, and
// when governance is off the returned executor is a transparent pass-through.
// Cfg.Resilience stays as the name registry routes reference (its local policy
// VALUES are not consumed — the governance rules document owns all policy
// values now, uniformly with every other starter).
func (t *RouteTable) buildExecutors() (map[string]chain.Executor, error) {
	if len(t.Cfg.Resilience) == 0 {
		return nil, nil
	}
	out := make(map[string]chain.Executor, len(t.Cfg.Resilience))
	for name := range t.Cfg.Resilience {
		// Always non-nil: a transparent pass-through when governance is off; the
		// real policy-carrying executor otherwise, observed under the same label
		// so trips/rejects/retries emit span + counter + histogram + access log.
		// The center composes the observe wrapper (and fault); this package names
		// neither.
		out[name] = t.ctr.ExecutorFor(gatewayLabel(name), gatewayLabel(name), nil, resilience.TimeoutRetry{})
	}
	return out, nil
}

// gatewayLabel is the governance service label of the policy named name — the
// label a governance rule matches and the one the executor's limiter/breaker state
// is scoped by, so both halves name the same service.
func gatewayLabel(name string) string { return "gateway:" + name }

// compileRoute assembles one Route: predicates, an upstream, the resilience
// executor its policy references, and the filter chain wrapping the proxy.
func (t *RouteTable) compileRoute(id string, raw RouteRaw, execs map[string]chain.Executor) (*Route, error) {
	preds, err := buildPredicates(raw)
	if err != nil {
		return nil, err
	}

	up, err := parseUpstream(raw.Upstream.Target, raw.Upstream.Discovery)
	if err != nil {
		return nil, err
	}

	var exec chain.Executor
	var service string
	if name := strings.TrimSpace(raw.Resilience.Policy); name != "" {
		e, ok := execs[name]
		if !ok {
			return nil, errutil.Explain(nil, "unknown resilience policy %q", name)
		}
		exec, service = e, gatewayLabel(name)
	}

	proxy, err := t.newProxyHandler(id, up, exec, service)
	if err != nil {
		return nil, err
	}

	filters, err := t.buildFilters(raw.Filters)
	if err != nil {
		return nil, err
	}

	// Wrap the proxy with the filters, outermost first, then a fixed base that
	// stamps the route id into the context and records metrics.
	h := proxy
	for i := len(filters) - 1; i >= 0; i-- {
		h = filters[i](h)
	}
	handler := t.instrument(id, h)
	if t.Cfg.Tracing.Enabled {
		handler = proxySpan(id, handler)
	}

	return &Route{ID: id, Priority: raw.Priority, Predicates: preds, Filters: filters, Upstream: up, handler: handler}, nil
}

// jwtAuthFilter resolves jwt-auth(<name>): a FilterWrapper bean under that
// name wins (an application's hand-built middleware), otherwise the name is
// looked up among the security.TokenValidator beans and the gateway wraps the
// bearer authentication around it.
func (t *RouteTable) jwtAuthFilter(args []string) (Filter, error) {
	if len(args) != 1 || strings.TrimSpace(args[0]) == "" {
		return nil, &parseError{what: "jwt-auth requires a bean name", token: strings.Join(args, ",")}
	}
	name := strings.TrimSpace(args[0])
	if w, ok := t.Wrappers[name]; ok {
		return w.Wrap, nil
	}
	if v, ok := t.Validators[name]; ok {
		return bearerAuthFilter(v), nil
	}
	return nil, errutil.Explain(nil, "gateway: no bean named %q for jwt-auth (want a security.TokenValidator or a FilterWrapper exported under that name)", name)
}

// buildFilters parses a route's filter list into an ordered slice of Filters.
// Self-contained filters come from the registry; bean-backed ones are
// resolved by name from the injected maps — lua from the wrapper map,
// jwt-auth from the wrapper map or, failing that, from the validator map —
// and rateLimit runs the request through a resilience executor built from
// its args.
func (t *RouteTable) buildFilters(spec string) ([]Filter, error) {
	tokens, err := splitFilters(spec)
	if err != nil {
		return nil, err
	}
	var out []Filter
	for _, tok := range tokens {
		name, args := tok.name, tok.args
		switch name {
		case "rateLimit":
			f, err := rateLimitFilter(args, t.limiterFor)
			if err != nil {
				return nil, err
			}
			out = append(out, f)
		case "jwt-auth":
			f, err := t.jwtAuthFilter(args)
			if err != nil {
				return nil, err
			}
			out = append(out, f)
		case "lua":
			if len(args) != 1 || strings.TrimSpace(args[0]) == "" {
				return nil, &parseError{what: name + " requires a wrapper bean name", token: strings.Join(args, ",")}
			}
			w, ok := t.Wrappers[strings.TrimSpace(args[0])]
			if !ok {
				return nil, errutil.Explain(nil, "gateway: no FilterWrapper bean named %q for %s filter (export it as gateway.FilterWrapper)", args[0], name)
			}
			out = append(out, w.Wrap)
		default:
			factory, ok := lookupFilter(name)
			if !ok {
				return nil, &parseError{what: "unknown filter", token: name}
			}
			f, err := factory(args)
			if err != nil {
				return nil, err
			}
			out = append(out, f)
		}
	}
	return out, nil
}

// filterToken is one parsed "name(args...)" entry from a filter list.
type filterToken struct {
	name string
	args []string
}

// splitFilters parses "a(1),b(x,y),c" into tokens, splitting on commas only at
// paren depth 0 so argument commas (addRequestHeader(X-From,gw)) are preserved.
func splitFilters(spec string) ([]filterToken, error) {
	spec = strings.TrimSpace(spec)
	if spec == "" {
		return nil, nil
	}
	var tokens []filterToken
	depth := 0
	start := 0
	flush := func(end int) error {
		part := strings.TrimSpace(spec[start:end])
		if part == "" {
			return nil
		}
		tok, err := parseFilterToken(part)
		if err != nil {
			return err
		}
		tokens = append(tokens, tok)
		return nil
	}
	for i := 0; i < len(spec); i++ {
		switch spec[i] {
		case '(':
			depth++
		case ')':
			depth--
			if depth < 0 {
				return nil, &parseError{what: "filter parentheses", token: spec}
			}
		case ',':
			if depth == 0 {
				if err := flush(i); err != nil {
					return nil, err
				}
				start = i + 1
			}
		}
	}
	if depth != 0 {
		return nil, &parseError{what: "unbalanced filter parentheses", token: spec}
	}
	if err := flush(len(spec)); err != nil {
		return nil, err
	}
	return tokens, nil
}

// parseFilterToken splits "name(a,b)" into its name and args; a bare "name"
// yields no args.
func parseFilterToken(s string) (filterToken, error) {
	open := strings.IndexByte(s, '(')
	if open < 0 {
		return filterToken{name: s}, nil
	}
	if !strings.HasSuffix(s, ")") {
		return filterToken{}, &parseError{what: "filter token", token: s}
	}
	name := strings.TrimSpace(s[:open])
	inner := s[open+1 : len(s)-1]
	var args []string
	for _, a := range strings.Split(inner, ",") {
		a = strings.TrimSpace(a)
		if strings.ContainsAny(a, ",()") {
			return filterToken{}, &parseError{
				what:  "filter value (the DSL has no escape for ','/'('/')' — use ${...} placeholders resolved at bind time or a custom filter via RegisterFilter)",
				token: a,
			}
		}
		args = append(args, a)
	}
	return filterToken{name: name, args: args}, nil
}

// parseUpstream parses a route's upstream target into an Upstream. A target of
// lb://<service> is discovery-backed; http(s)://host[:port] is direct. The
// load-balancing strategy and suspension policy are not parsed here — they are
// governance rules applied to the live pool at compile time and on every push.
func parseUpstream(target, disc string) (*Upstream, error) {
	target = strings.TrimSpace(target)
	if target == "" {
		return nil, &parseError{what: "missing upstream target", token: ""}
	}
	if svc, ok := strings.CutPrefix(target, "lb://"); ok {
		if svc == "" {
			return nil, &parseError{what: "lb:// upstream without a service name", token: target}
		}
		return &Upstream{Service: svc, Discovery: disc}, nil
	}
	u, err := url.Parse(target)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, &parseError{what: "upstream target (want lb://name or http(s)://host)", token: netutil.RedactURL(target)}
	}
	return &Upstream{URL: u}, nil
}
