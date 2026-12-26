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

// Package httpx is the runtime assembler behind the declarative HTTP client
// (the OpenFeign / @HttpExchange equivalent). Go has no runtime proxy, so the
// call sites are produced by gs-http-gen; this package supplies the transport
// they run on. A generated client only holds an *http.Client, and [NewTransport]
// builds that client's http.RoundTripper by wiring together the three stdlib
// abstractions a microservice call needs, all behind the single http.RoundTripper
// seam already used by resilience and the otelhttp transport:
//
//   - discovery — when in-process discovery applies (a ServiceName is given and
//     the process is not in mesh mode), a [discovery.NewResolver] keeps a fresh
//     endpoint snapshot (freshness lives inside the backend); in mesh mode a
//     sidecar owns discovery+LB, so this layer is skipped;
//   - loadbalance — a [loadbalance.Pool] picks one live endpoint per request
//     (any of the registered strategies, plus optional outlier suspension) and the
//     transport rewrites the request host to it;
//   - resilience — an executor wraps the whole chain so rate limiting, circuit
//     breaking and retry protect every call; because it sits outside the
//     balancer, a retry re-picks a fresh endpoint and the breaker keys on the
//     logical service name. When no explicit executor is supplied, it comes from
//     the injected [resilience.Manager] under Service — the same
//     [resilience.Manager.Wrap] path every other client starter uses;
//   - TLS — the certificate surface for https targets is built into the base
//     transport;
//
// Observability is built in, not layered on by a starter: the base transport is
// wrapped with otelhttp so every call carries a client span, and the resilience
// executor carries observe (applied by the manager when it builds the executor)
// plus fault, so each call emits outcome-classified metrics and an access log
// (gated by Observability). With no
// OTel SDK registered these are no-ops, so the transport stays usable bare. The
// package never imports a concrete starter; the governance authority reaches it
// as the beans [NewTransport] takes — a [resilience.Manager], a [fault.Manager]
// and a [loadbalance.Manager] for the selection half — never through a
// package-level seam.
package httpx

import (
	"context"
	"net"
	"net/http"

	"go-spring.org/cloud/discovery"
	"go-spring.org/cloud/governance/capability/label"
	"go-spring.org/cloud/governance/dataplane/outbound"
	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	"go-spring.org/cloud/governance/dataplane/outbound/loadbalance"
	observability "go-spring.org/cloud/governance/dataplane/outbound/observe"
	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
	"go-spring.org/cloud/propagate"
	"go-spring.org/cloud/security"
	"go-spring.org/cloud/traffic"
	"go-spring.org/log"
	"go-spring.org/stdlib/errutil"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
)

// Config describes how to assemble the transport for one declarative client.
// Exactly one addressing mode applies: leave ServiceName empty for a direct
// address (the generated client's Target is dialed as-is) or set it to route
// through service discovery and load balancing.
type Config struct {
	// ServiceName is the logical name resolved through discovery. When empty the
	// transport falls back to Addr (or, if that is empty too, the request host
	// set by the generated client) — no discovery, no load balancing.
	ServiceName string

	// Scheme narrows discovery to endpoints of one transport scheme (e.g. "tls",
	// "https"). Empty (the default) returns every scheme; set it when a service
	// exposes both plain and secure instances and this client should reach only
	// one. Only consulted when ServiceName is set.
	Scheme string

	// Addr is the direct "host:port" used when ServiceName does not route —
	// empty, or ignored in mesh mode. An Addr set alongside a routing
	// ServiceName is unused (the starter already warned; see
	// discovery.Addressing for the family-wide precedence). The transport
	// rewrites every request to it, so the injected client fully owns addressing
	// and the generated client's Target field need not be set.
	Addr string

	// Discovery is the discovery backend that resolves ServiceName. The caller
	// (a starter) injects the backend bean its config cites; required when
	// ServiceName is set.
	Discovery discovery.Discovery

	// TLS configures the certificate surface for https targets (client key pair,
	// CA bundle, expected peer name, insecure escape hatch). Off by default; when
	// enabled it is wired into the base transport, so Scheme "https"/"tls" gets
	// verifiable TLS instead of system defaults. Ignored when Base is set — an
	// explicit Base owns the dialer.
	TLS security.TLSConfig

	// Service is the governance service label protecting this client (e.g.
	// "http:user-svc") — the name a governance rule matches. When empty it is derived
	// as label.ServiceLabel("http", ServiceName, Addr): ServiceName wins
	// whenever set, only an entry with no service-name falls back to its address,
	// so the label stays stable across addressing-mode switches. Set it
	// explicitly to decouple the label from addressing entirely. Distinct from
	// ServiceName, which is what discovery resolves; this is what governance
	// protects.
	Service string

	// Executor is a pre-built resilience executor. When set it is used instead of
	// the injected [resilience.Manager]'s chain; when non-nil it takes precedence:
	// the caller builds the executor (e.g. from a centralized governance center
	// that owns its hot-reload), and httpx only wraps the transport with it. This
	// lets a caller attach a policy that refreshes externally without httpx
	// knowing about the governance source. WrapExec still wraps it (fault/observe).
	Executor chain.Executor

	// WrapExec, when non-nil, replaces the default executor wrap (fault over the
	// raw executor, with observe added here only when the executor came from the
	// driver/chain.Executor escape hatches rather than from the manager) — the escape
	// hatch for a caller that needs its own ordering or extra layers. nil means
	// the default wrap.
	WrapExec func(chain.Executor) chain.Executor

	// Base is the raw underlying transport every request ultimately flows
	// through — tracing is layered on top of it by this package, so pass the
	// plain dialer (a TLS-configured clone), not an instrumented one. nil means
	// http.DefaultTransport.
	Base http.RoundTripper

	// WrapTransport, when non-nil, receives the fully assembled transport
	// (otel base → discovery/LB → resilience → traffic) and returns the
	// outermost RoundTripper to use. It is the user extension seam — the place
	// to bolt on a custom metric, an auth header, a request filter, or any
	// cross-cutting concern — without having to replace the whole chain or
	// disable the built-in layers. Applied outermost, so it sees each request
	// before the built-in layers; to detect load-test traffic from a wrapper,
	// ask the injected `traffic.IsLoadTest`(req.Context()) (the ctx is tagged
	// at every layer).
	WrapTransport func(http.RoundTripper) http.RoundTripper
}

// NewTransport assembles the http.RoundTripper for cfg and returns it together
// with a close function that releases what the transport owns — an executor it
// built itself, the discovery watch. An executor taken from [resilience.Manager]
// is not released here: the manager owns it for the process lifetime. It fails
// fast when ServiceName is set but the discovery backend or load-balancing
// strategy cannot be resolved, so misconfiguration surfaces at wiring time
// rather than on the first request.
//
// center is the runtime bean the caller received from the container;
// it must not be nil — the wiring fails fast when no center bean exists, and a
// standalone caller assembles one from a field literal and Runtime.Init first.
// Every request is stamped with the runtime's traffic convention — the
// application's when it provides one, go-spring's default otherwise.
func NewTransport(cfg Config, runtime *outbound.Runtime) (rt http.RoundTripper, close func() error, err error) {
	return NewTransportContext(log.RootFields(), cfg, runtime)
}

// NewTransportContext is [NewTransport] deriving its startup work (the initial
// discovery resolve and selection-chain registration) from ctx instead of a
// fresh root.
func NewTransportContext(ctx context.Context, cfg Config, runtime *outbound.Runtime) (rt http.RoundTripper, close func() error, err error) {
	prop := runtime.Traffic

	// Base dialer: an explicit Base wins; otherwise DefaultTransport, cloned with
	// the configured TLS surface when enabled (nil BuildClient keeps system
	// defaults, so a plain http route is untouched).
	base := cfg.Base
	if base == nil {
		base = http.DefaultTransport
		if tlsCfg, e := cfg.TLS.BuildClient(); e != nil {
			return nil, nil, e
		} else if tlsCfg != nil {
			t := http.DefaultTransport.(*http.Transport).Clone()
			t.TLSClientConfig = tlsCfg
			base = t
		}
		// The governed default transport honors the governance connection
		// budget: a blackholed endpoint fails at connect-timeout instead of the
		// 30s default dial cap (which still applies when no budget is staged).
		// An explicit Base owns its dialer and is left untouched.
		if t, ok := base.(*http.Transport); ok && t.DialContext != nil {
			inner := t.DialContext
			t.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
				if rd, has := chain.RoundFrom(ctx); has && rd.ConnectTimeout > 0 {
					var cancel context.CancelFunc
					ctx, cancel = context.WithTimeout(ctx, rd.ConnectTimeout)
					defer cancel()
				}
				return inner(ctx, network, addr)
			}
		}
	}
	// Trace: wrap the raw base with otelhttp so every call carries a client
	// span and propagates trace context. A no-op (and effectively free) when no
	// OTel SDK is registered.
	base = otelhttp.NewTransport(base)

	closeFns := []func() error{}

	var picker loadbalance.Picker // endpoint selection, armed below for both dynamic and static addressing

	// Discovery + load balancing. Mesh mode wins over a configured service-name:
	// the sidecar owns discovery+LB, so requests flow to whatever host the caller
	// set (the service's stable mesh address). Freshness lives inside the
	// discovery backend, so the resolver has no resources to release.
	if runtime.UsesDiscovery(cfg.ServiceName) {
		if cfg.Discovery == nil {
			return nil, nil, errutil.Explain(nil, "httpx: service-name %q is set without a discovery backend", cfg.ServiceName)
		}
		resolver, err := discovery.NewResolver(ctx, cfg.Discovery, cfg.ServiceName, cfg.Scheme)
		if err != nil {
			return nil, nil, err
		}
		// Endpoint selection is governed unconditionally: the chain is built
		// through the center's manager and registers itself under the service's
		// label as it is built. A caller-supplied Executor replaces the
		// PROTECTION executor below (see the switch), but it no longer opts the
		// client out of selection governance.
		//
		// Building the chain IS the registration: the selection in force applies
		// from the first request, and a rule that moves this service's selection
		// REBUILDS the whole chain — balancer, tracker and pool — rather than
		// retuning it. The chain owns a suspension tracker unconditionally
		// (disabled until a rule sets thresholds), so outlier suspension is a
		// governance decision with no wiring cost when governance is off.
		//
		// The resolver (bound by-name re-read of the backend snapshot) feeds the
		// chain as its endpoint source, so it follows the naming service in real
		// time.
		ch, cerr := runtime.LoadBalance.Chain(ctx, resolver, cfg.service())
		if cerr != nil {
			return nil, nil, cerr
		}
		picker = ch
	} else if cfg.Addr != "" {
		// The static arm of the same seam (see [loadbalance.NewStaticPool]): a
		// fixed-address client runs the same round/pick/settle machinery — no
		// suspension (a fixed set has no recovery channel), failover exclusion
		// intact — so every round stages the configured Addr as its peer and
		// the routed transport rewrites onto it. An empty Addr leaves the
		// request's own host untouched (the generated client's Target).
		sp, serr := loadbalance.NewStaticPool(cfg.service(), cfg.Addr)
		if serr != nil {
			return nil, nil, errutil.Explain(serr, "httpx: fixed-address transport for %q", cfg.Addr)
		}
		picker = sp
	}
	// One routing transport serves both modes: with addressing in the chain —
	// governed or static — every ROUND stages its picked peer on the request
	// context and the transport rewrites onto it; a retry re-picks and may land
	// elsewhere (a one-address static pool always re-stages the same Addr). With
	// no picker armed (an empty Addr), the request's own host is left untouched
	// (the generated client's Target).
	base = &routedTransport{base: base}

	// Resilience wraps the routing transport so a retry re-picks
	// the balancer and picks a fresh endpoint, and the breaker keys on
	// cfg.service() — the same label the policy is resolved under, so limiter/
	// breaker state and rule names agree with the governance rule that armed
	// them. Two executor sources, first match wins: a pre-built chain.Executor, or
	// — the default, and the same path every other client starter takes — the
	// injected [resilience.Manager] under Service. The manager owns that engine:
	// it is built once per label, shared by every user of the label, follows a
	// policy change, and is a transparent pass-through when governance is off.
	var raw chain.Executor
	managerOwned := false
	switch {
	case cfg.Executor != nil:
		raw = cfg.Executor
	default:
		raw = runtime.Resilience.Wrap(cfg.service(), nil, resilience.TimeoutRetry{})
		managerOwned = true
		// The chain's endpoint-selection half follows the governance rule through
		// the registration its construction performed — the protection policy
		// reaches the executor, the selection reaches the chain, and each change
		// takes effect on its own path. Direct addressing has no chain.
	}

	// Default stack, written in the order it runs: fault innermost (its next is
	// nil, so it fires just before the real call), resilience in the middle (its
	// retry loop runs the fault per attempt), observability outermost. The
	// manager-owned path relies on otelhttp for its client span, so it adds no
	// observe layer; a caller's executor is observed here. WrapExec replaces the
	// stack entirely and receives the raw executor either way.
	// Addressing rides the chain, inside the retry loop: every round picks its
	// endpoint and settles the outcome with the picker's tracker. The default
	// path composes it between resilience and fault (a retry re-picks, a failed
	// peer is excluded); a caller-supplied executor owns its own retry loop, so
	// there the picker wraps it from OUTSIDE — one pick and one settlement per
	// call, not per round, which is the most a foreign stack permits.
	if picker != nil && (cfg.WrapExec != nil || cfg.Executor != nil) {
		raw = loadbalance.Wrap(picker, raw)
	}
	var exec chain.Executor
	switch {
	case cfg.WrapExec != nil:
		exec = cfg.WrapExec(raw)
	case cfg.Executor != nil:
		exec = observability.WrapClientExecutor(
			runtime.ClientFault.WrapClientExecutor(raw), "http", cfg.service(), runtime.ClientMetrics)
	default:
		inner := runtime.ClientFault.WrapClientExecutor(nil)
		if picker != nil {
			inner = loadbalance.Wrap(picker, inner)
		}
		exec = runtime.Resilience.Wrap(cfg.service(), inner, resilience.TimeoutRetry{})
	}
	base = resilience.NewRoundTripper(base, exec, cfg.service(), func(req *http.Request) chain.Operation {
		return callFor(req, prop)
	})
	// The process-owned manager's engine lives for the process, so it is never
	// closed with one transport; an httpx-built chain releases its own stack.
	if !managerOwned {
		closeFns = append(closeFns, exec.Close)
	}

	// Traffic: inject the load-test marker onto every outbound request when the
	// call's ctx carries it, so downstream hops can recognise synthetic load and
	// route/isolate/tag it. Sits above resilience so each retry attempt carries
	// the marker (the header is set on the original request, which the retry
	// loop reuses), and below the user WrapTransport so a custom wrapper can
	// still observe or override the header. Inert — and effectively free —
	// unless the propagator reports the ctx as load-test traffic.
	base = &trafficTransport{base: base, prop: prop}

	// User extension seam: the outermost layer, applied last so it wraps the
	// complete built-in stack (traffic included).
	if cfg.WrapTransport != nil {
		base = cfg.WrapTransport(base)
	}

	return base, func() error { return closeAll(closeFns) }, nil
}

// trafficTransport injects the load-test marker header onto each request when
// the request's context is a load-test context, then delegates to base. It is
// the outbound seam for [go-spring.org/cloud/traffic] on the HTTP client path.
type trafficTransport struct {
	base http.RoundTripper
	prop traffic.Propagator
}

// callFor declares each outbound HTTP call so the client stack names it: the
// system ("http") and the action ("METHOD path") a governance or fault rule
// matches on. Without it no rule could target one endpoint of this client. The
// path is the concrete request path (a client has no route
// template); a rule that must cover a family of paths uses [matcher.ActionMatch]
// with a Prefix.
func callFor(req *http.Request, prop traffic.Propagator) chain.Operation {
	path := ""
	if req.URL != nil {
		path = req.URL.Path
	}
	return chain.HTTPOp(req.Context(), prop, req.Method, path)
}

func (t *trafficTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	// The header adapter writes through Header.Set, so the key lands in
	// canonical spelling and reads back through Get.
	t.prop.Inject(req.Context(), propagate.Header(req.Header))
	return t.base.RoundTrip(req)
}

// routedTransport rewrites each request onto the endpoint the addressing stage
// picked for the round (staged on the request context, see chain.RoundFrom): a
// retry re-picks, so it can land on another endpoint. With no peer staged — no
// picker armed — the request's own host flows through untouched.
type routedTransport struct {
	base http.RoundTripper
}

func (t *routedTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	addr := ""
	if rd, ok := chain.RoundFrom(req.Context()); ok {
		addr = rd.Peer.Addr
	}
	if addr == "" {
		return t.base.RoundTrip(req)
	}

	// Clone before mutating: net/http may retry and the resilience layer above
	// reuses the original request across attempts.
	r := req.Clone(req.Context())
	r.URL.Host = addr
	r.Host = addr
	return t.base.RoundTrip(r)
}

// service derives the governance service label: explicit Service wins;
// otherwise the routing identity — service-name whenever it is set (it is
// what routes the entry), else the direct address.
func (c Config) service() string {
	if c.Service != "" {
		return c.Service
	}
	return label.ServiceLabel("http", c.ServiceName, c.Addr)
}

func closeAll(fns []func() error) error {
	var firstErr error
	for i := len(fns) - 1; i >= 0; i-- {
		if err := fns[i](); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}
