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

// Package StarterGateway is a standalone API gateway starter (Server class,
// self-owned port). It brings the Spring Cloud Gateway Route/Predicate/Filter
// model to Go-Spring using idiomatic Go rather than a runtime DSL: a Predicate
// is a func(*http.Request) bool, a Filter is a func(next http.Handler)
// http.Handler, and routing is plain function composition.
//
// Routes are declared under spring.gateway.routes.<id> and are hot-reloadable:
// the route table binds them through a gs.Dync field, so any standard config
// refresh (starter-config-file volume watch, starter-config-nacos, ...) rebinds
// them with no gateway-specific machinery. Each route is recompiled lazily when
// a request reaches it with a changed raw value; a route that fails to compile
// keeps serving its previous compiled version (if any) and the other routes are
// unaffected, so a bad edit never takes the gateway down.
//
// Upstreams are either direct (http(s)://host:port) or discovery-backed
// (lb://<service>), the latter reusing cloud/discovery + cloud/governance/dataplane/outbound/loadbalance.
// Forwarding runs through cloud/governance/dataplane/outbound/resilience for retry/circuit-breaking; its
// metrics ride the OTel pipeline, exposed by starter-otel's Prometheus exporter on the actuator /metrics port.
package StarterGateway

import (
	"go-spring.org/spring/gs"
	"go-spring.org/spring/starter"
)

func init() {
	// Catalog entry for /components; the route table's full shape stays in the
	// hand-written schema.json.
	starter.Component("gateway",
		starter.Kind("gateway"),
		starter.ConfigSchema(&starter.Schema{
			Title:       "spring.gateway",
			Type:        "object",
			Description: "Reverse proxy route table under spring.gateway, hot-reloadable; binds no single config struct.",
		}),
	)

	// Shared instrument set for the route table. Its metrics ride the OTel
	// pipeline; there is no private endpoint to keep in sync with it.
	gs.Provide(NewOTelObserver).
		Name("gateway.observer").
		Condition(gs.OnMissingBean[Observer]())

	// The compiled, hot-reloadable route table. Its ${spring.gateway} config
	// and optional FilterWrapper beans (jwt-auth, lua) are populated by field
	// injection; the runtime is collected by the constructor, and with
	// it the discovery directory (lb:// upstreams resolve their label against it)
	// and the authorities it drives per-route protection and endpoint selection
	// with; initial route compilation runs in Init (after field injection), so a
	// bad initial config fails startup whether or not the server is registered,
	// and later edits compile lazily per route on the request that reaches them.
	// Discovery runs inside the backend (loaders have no resources), so there is
	// no destroy half to register.
	//
	// The runtime is injected by type — the family's sole injection point,
	// handing out the resilience/loadbalance authorities and the discovery
	// directory — as is the required limiter factory.
	gs.Provide(newRouteTable, gs.ContextArg()).
		Name("gateway.route-table").
		Init((*RouteTable).Init)

	// The listen-port server, wired into graceful drain as a gs.Server. Named
	// so it coexists with the application's main HTTP server (which also
	// exports gs.Server) without a duplicate-bean clash.
	gs.Provide(newGatewayServer, gs.IndexArg(0, gs.ContextArg())).
		Name("gateway.server").
		As[gs.Server]().
		Condition(gs.OnProperty("spring.gateway.server.addr"))

	// Report gateway health, unless the user turned it off (spring.gateway.health
	// = false). The metrics need no contribution: they are OTel instruments now,
	// so starter-otel's Prometheus exporter exposes them on the same /metrics
	// (actuator management port) as the rest of the application.
	//
	// The health bean is a single top-level contribution with no config-bearing
	// closure around it, so the switch is a property condition (the framework's
	// idiom for a default-on top-level bean) rather than a Config field: reading
	// one bool should not force a second bind of the whole route table.
	gs.Provide(newGatewayHealth).
		Name("gateway.health").
		Condition(gs.OnProperty("spring.gateway.health").HavingValue("true").MatchIfMissing())

	// The self-contained filter factories (implementations in filter.go).
	RegisterFilter("stripPrefix", stripPrefixFilter)
	RegisterFilter("prefixPath", prefixPathFilter)
	RegisterFilter("addRequestHeader", headerFilter(reqHeader, headerAdd))
	RegisterFilter("setRequestHeader", headerFilter(reqHeader, headerSet))
	RegisterFilter("removeRequestHeader", headerFilter(reqHeader, headerRemove))
	RegisterFilter("addResponseHeader", headerFilter(respHeader, headerAdd))
	RegisterFilter("setResponseHeader", headerFilter(respHeader, headerSet))
	RegisterFilter("removeResponseHeader", headerFilter(respHeader, headerRemove))
	RegisterFilter("rewriteHost", rewriteHostFilter)
	RegisterFilter("preserveHostHeader", preserveHostFilter)
	RegisterFilter("requestId", requestIDFilter)
	// rateLimit is deliberately NOT registered here: it needs a limiter backend,
	// which lives in the container, so the route table handles it directly (see
	// RouteTable.buildFilters) rather than through this self-contained factory
	// registry.
}
