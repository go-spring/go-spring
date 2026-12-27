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
	"fmt"
	"net/http"
	"net/http/httputil"
	"net/url"

	"go-spring.org/cloud/discovery"
	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	"go-spring.org/cloud/governance/dataplane/outbound/loadbalance"
	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
	balancer "go-spring.org/cloud/loadbalance"
	"go-spring.org/cloud/traffic"
	"go-spring.org/log"
)

// picker chooses the concrete target address for one request and returns a done
// callback the proxy invokes with the request outcome (feeding load-balancer
// accounting and outlier suspension). For a direct upstream the address is fixed
// and done is a no-op.
type picker func(r *http.Request) (target *url.URL, done func(err error), err error)

// buildPicker returns a picker for an upstream. A direct http(s):// upstream
// yields a fixed target; an lb://<service> upstream resolves through discovery
// and an endpoint-selection chain that re-reads the service's live endpoint
// snapshot on each pick (freshness lives inside the discovery backend).
func (t *RouteTable) buildPicker(routeID string, up *Upstream) (picker, error) {
	if up.URL != nil {
		u := up.URL
		return func(*http.Request) (*url.URL, func(error), error) {
			return u, func(error) {}, nil
		}, nil
	}

	chain, err := t.chainFor(routeID, up)
	if err != nil {
		return nil, err
	}
	return func(r *http.Request) (*url.URL, func(error), error) {
		pick, err := chain.Pick(r.Context(), balancer.PickInfo{HashKey: clientIP(r)}, nil)
		if err != nil {
			return nil, nil, err
		}
		u := &url.URL{Scheme: "http", Host: pick.Endpoint.Addr}
		done := func(err error) { pick.Complete(r.Context(), err) }
		return u, done, nil
	}, nil
}

// chainFor returns the endpoint-selection chain for an lb:// service, built over
// a discovery resolver bound to the backend bean the upstream's label cites. Each
// chain starts on round-robin with a disabled suspension tracker: both the
// strategy and the suspension thresholds are governance decisions (the rule
// matching "gateway:<route-id>"), which REGISTER the chain and rebuild it from
// scratch when the selection moves. A route to a service that fails repeatedly
// therefore drops the instance from its candidate set for the cool-down, so a
// zombie upstream stops generating 502s until it proves itself again.
// Resolver freshness lives inside the discovery backend and the resolver has no
// background watch, so the chain has no resources to release.
//
// The chain is CACHED per route id and REUSED across route compiles, and it is
// registered under its governance label ONCE, here, at creation. Registration is
// permanent and one-service-one-chain (see loadbalance.Manager.Chain), so
// compiling into a fresh chain would either strand the old registration and
// pin a discarded chain, or fail as a duplicate. A route whose target (discovery
// backend or service) changed cannot repoint its chain: its resolver is a
// different service and the label is already registered, so the compile fails
// fast for the operator to notice.
func (t *RouteTable) chainFor(routeID string, up *Upstream) (*loadbalance.Chain, error) {
	t.chainsMu.Lock()
	defer t.chainsMu.Unlock()

	disName := up.Discovery
	if disName == "" {
		disName = t.discovery
	}
	if e, ok := t.chains[routeID]; ok && e.disc == disName && e.service == up.Service {
		return e.chain, nil
	}
	if disName == "" {
		return nil, &parseError{what: "lb:// upstream without a discovery backend (set upstream.discovery or spring.gateway.discovery)", token: up.Service}
	}
	if !t.ctr.UsesDiscovery(up.Service) {
		// Mesh mode wins: the sidecar owns discovery+LB, and an lb:// upstream
		// carries no address of its own to fall back to, so the route table
		// cannot honor it. Point the operator at the direct-URL form instead of
		// silently building a chain over an empty source.
		return nil, &parseError{what: "lb:// upstream requires in-process discovery, but the process runs in mesh mode; route to the service's stable address with an http(s):// upstream instead", token: up.Service}
	}
	d, ok := t.disc.Get(disName)
	if !ok || d == nil {
		return nil, &parseError{what: fmt.Sprintf("lb:// upstream cites discovery backend %q but no such backend exists (registered: %v)", disName, t.disc.Names()), token: up.Service}
	}
	resolver, err := discovery.NewResolver(t.ctx, d, up.Service, "")
	if err != nil {
		return nil, err
	}
	// Round-robin is only the starting strategy, and the tracker starts
	// disabled: both are governance decisions now (the rule matching
	// "gateway:<route-id>"). Building the chain under that label is what
	// registers it, so the selection in force applies from the first request.
	chain, err := t.lbMgr.Chain(resolver, gatewayLabel(routeID))
	if err != nil {
		return nil, err
	}
	if t.chains == nil {
		t.chains = make(map[string]chainEntry)
	}
	t.chains[routeID] = chainEntry{chain: chain, disc: disName, service: up.Service}
	return chain, nil
}

// newProxyHandler assembles the terminal handler of a route's chain: a reverse
// proxy whose Transport is wrapped with the route's resilience executor so
// retries and circuit breaking happen on the forwarding hop. exec may be nil
// (no resilience configured), in which case NewRoundTripper returns the base
// transport unchanged. service is the label exec was built under (the route's
// policy name, see gatewayLabel): routes sharing a policy share an executor and
// therefore a label, so limiter/breaker state is scoped per policy, not per route.
//
// The target is picked once in the outer handler (not the Director) so a pick
// failure — no live upstream instance — is a clean 503 instead of a dial to an
// empty host. The Director then just applies the chosen target; on a resilience
// retry the same target is reused.
func (t *RouteTable) newProxyHandler(routeID string, up *Upstream, exec chain.Executor, service string) (http.Handler, error) {
	pick, err := t.buildPicker(routeID, up)
	if err != nil {
		return nil, err
	}

	base := http.DefaultTransport.(*http.Transport).Clone()
	var prop traffic.Propagator
	if t.ctr != nil {
		prop = t.ctr.Traffic
	}
	transport := resilience.NewRoundTripper(base, exec, service, prop, nil)

	rp := &httputil.ReverseProxy{
		Transport: transport,
		Director: func(req *http.Request) {
			tg, _ := req.Context().Value(targetKey{}).(*url.URL)
			req.URL.Scheme = tg.Scheme
			req.URL.Host = tg.Host
			if preserve, _ := req.Context().Value(preserveHostKey{}).(bool); !preserve {
				req.Host = tg.Host
			}
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			log.Warn(r.Context(), log.TagAppDef, "gateway: route upstream failed", log.String("route", routeID), log.Err(err))
			http.Error(w, "502 Bad Gateway", http.StatusBadGateway)
		},
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		target, done, err := pick(r)
		if err != nil {
			log.Warn(r.Context(), log.TagAppDef, "gateway: route no upstream", log.String("route", routeID), log.Err(err))
			http.Error(w, "503 Service Unavailable", http.StatusServiceUnavailable)
			return
		}
		sw := &statusWriter{ResponseWriter: w}
		r = r.WithContext(context.WithValue(r.Context(), targetKey{}, target))
		rp.ServeHTTP(sw, r)
		if sw.status >= 500 {
			done(errUpstreamStatus)
		} else {
			done(nil)
		}
	}), nil
}

type targetKey struct{}

// errUpstreamStatus marks a 5xx forwarded response as a failure for the
// load-balancer's outlier tracker.
var errUpstreamStatus = &parseError{what: "upstream status", token: "5xx"}

// statusWriter captures the response status so the proxy can report success or
// failure to the load-balancer done callback.
type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}
