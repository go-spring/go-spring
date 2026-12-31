# starter-gateway

[English](README.md) | [中文](README_CN.md)

`starter-gateway` is a standalone API gateway that runs on its own listen port
(`:9440` by default) alongside your application. It brings the Spring Cloud
Gateway **Route / Predicate / Filter** model to Go-Spring, but expressed in
idiomatic Go rather than a runtime DSL: a predicate is a
`func(*http.Request) bool`, a filter is a `func(next http.Handler) http.Handler`,
and routing is plain function composition.

Routes are declared entirely in config under `spring.gateway.routes.<id>` and
are **hot-reloadable** — any standard config refresh (a `starter-config-file`
volume watch, `starter-config-nacos`, ...) rebinds them with no gateway-specific
machinery. Each route is recompiled lazily when a request reaches it with a
changed raw value; a route that fails to compile keeps its previous compiled
version (if any) and the other routes are unaffected, so a bad edit never takes
the gateway down.

Upstreams are either **direct** (`http(s)://host:port`) or **discovery-backed**
(`lb://<service>`), the latter reusing `cloud/discovery` + `cloud/governance/dataplane/outbound/loadbalance`.
Forwarding runs through `cloud/governance/dataplane/outbound/resilience` for retry / circuit-breaking / rate
limiting. Its own metrics are OTel instruments (`gateway.requests`,
`gateway.active_requests`, `gateway.route_reload_errors`), so they surface through whatever
pipeline the application configured — starter-otel's Prometheus exporter serves them on
the actuator `/metrics`, beside every other component's.

## Installation

```bash
go get go-spring.org/starter-gateway
```

## Quick Start

### 1. Import the `starter-gateway` Package

Routes are pure config, so no application bean is required — a blank import is
enough. Refer to the [main.go](examples/basic/main.go) file.

```go
import _ "go-spring.org/starter-gateway"
```

### 2. Declare Routes in Config

Add route configuration in your project's [configuration file](examples/basic/conf/app.properties).
Each route has an id, a set of predicates, an optional filter chain, and an
upstream target:

```properties
spring.gateway.server.addr=:9440

spring.gateway.routes.api.predicates.path=/api/**
spring.gateway.routes.api.filters=stripPrefix(1),addRequestHeader(X-From,gw)
spring.gateway.routes.api.upstream.target=http://127.0.0.1:19000
```

### 3. Run

The gateway starts as a `gs.Server` on its listen port. A request to
`http://127.0.0.1:9440/api/echo` is matched by the `api` route, has its `/api`
prefix stripped, gets the `X-From: gw` header injected, and is forwarded to the
upstream. An unmatched path returns `404` from the gateway itself.

## Predicates

All predicates on a route are combined with logical **AND**; a route with no
predicates is a catch-all. Declared under `spring.gateway.routes.<id>.predicates.*`:

| Key | Meaning | Example |
| --- | --- | --- |
| `path` | ant-style path pattern (`*` one segment, `**` any) | `/api/orders/**` |
| `methods` | comma list of HTTP methods | `GET,POST` |
| `host` | exact host or `*.suffix` wildcard | `*.examples/basic/.com` |
| `headers` | `K:V;K2:V2`, all required | `X-Env:prod` |
| `queries` | `k=v;k2=v2`, all required | `version=2` |
| `after` | RFC3339 time; match only after it | `2026-01-01T00:00:00Z` |

## Filters

Filters wrap the proxy handler outermost-first in declaration order, listed under
`spring.gateway.routes.<id>.filters` as `name(args...)` entries:

| Filter | Effect |
| --- | --- |
| `stripPrefix(n)` | drop the first `n` path segments |
| `prefixPath(p)` | prepend a fixed path prefix |
| `addRequestHeader(k,v)` / `setRequestHeader(k,v)` / `removeRequestHeader(k)` | mutate request headers |
| `addResponseHeader(k,v)` / `setResponseHeader(k,v)` / `removeResponseHeader(k)` | mutate response headers |
| `rewriteHost(h)` | override the outbound Host header |
| `preserveHostHeader` | keep the incoming Host instead of the upstream's |
| `requestId([header])` | ensure an `X-Request-Id` (or a named header) is present |
| `rateLimit(rate=..,burst=..,...)` | throttle through the resilience executor |
| `jwt-auth(<bean>)` | bearer authentication through the `security.TokenValidator` bean named `<bean>` (401 with an RFC 6750 challenge); a `FilterWrapper` of the same name wins |
| `lua(<bean>)` | delegate to a bean-backed `FilterWrapper` (see below) |

Register your own filter with `StarterGateway.RegisterFilter(name, factory)`.

## Upstreams and Load Balancing

* **Direct**: `upstream.target=http://host:port` forwards straight to that address.
* **Discovery**: `upstream.target=lb://<service>` resolves live instances through
  `cloud/discovery` and picks one with `cloud/governance/dataplane/outbound/loadbalance`. Set
  a load-balancing strategy (`round_robin` default, or `least_conn` /
  `consistent_hash` / `weighted`) plus optional outlier suspension: an upstream
  instance that fails repeatedly is suspended for a cool-down and readmitted via
  a half-open trial. Both are governance rules matched by `gateway:<route-id>`
  (`balancer` / `request-failures` / `suspend-for`) that rebuild the
  route's selection chain from scratch, not keys on the route
  and `upstream.discovery` (backend name), or a gateway-wide default via
  `spring.gateway.discovery`.

## Resilience

Named policies under `spring.gateway.resilience.<name>` mirror `resilience.Policy`
(rate limit, burst, error threshold, open duration, max concurrent, retries,
timeout). A route references one by `resilience.policy=<name>`; routes sharing a
policy share pooled breaker/limiter state.

## Observability

* The gateway's metrics ride the OTel pipeline like every other component's:
  `gateway.requests` (by `gateway.route`, `status` and `http.response.status_code`),
  `gateway.active_requests`, `gateway.route_reload_errors`. With starter-otel they are
  exposed by its Prometheus exporter on the actuator `/metrics`; the gateway keeps no
  endpoint of its own.
* One access-log line per proxied request (`gateway.route`, `status`,
  `http.request.method`, `url.path`, `http.response.status_code`, `duration_ms`).
* `luafilter` logs — filter creation and Lua `print` output — carry tag `_app_lua_filter`,
  tunable via `logger.<name>.tag=_app_lua_filter`.
* A `health.Indicator` named `gateway` reports UP as long as the route table is
  loaded (contributed unless `spring.gateway.health=false`).

## Core Features

The [main.go](examples/basic/main.go) program demonstrates and asserts:

* **Route + predicate matching** — `/api/**` is routed while an unmatched path
  gets a clean `404` without contacting any upstream.
* **Filter chain** — the `/api` prefix is stripped and an `X-From` header is
  injected before the upstream sees the request.

## Advanced Features

* **Hot reload** — routes bind through a `gs.Dync` map; each route is recompiled
  lazily when a request reaches it with a changed raw value. A route that fails
  to compile keeps serving its previous compiled version (if any); other routes
  are unaffected.
* **TLS / mTLS** — set `spring.gateway.server.tls.enabled=true` with `cert-file`/
  `key-file`; adding `ca-file` turns on mutual TLS (clients must present a cert).
* **Graceful drain** — the gateway is a `gs.Server`, so it listens early (a port
  clash fails startup), serves only after readiness, and drains in-flight requests
  on shutdown.
* **Bean-backed filters** — `jwt-auth(<bean>)` resolves the process's
  `security.TokenValidator` bean by name (what `starter-oauth2-resourceserver`
  or `starter-luohua` contribute) and the gateway wraps the bearer
  authentication around it with the shared security primitives
  (`ParseBearerToken` / `WithAuthentication` / `BearerChallenge`) — no starter
  has to export a `gateway.FilterWrapper`; a `FilterWrapper` of the same name
  wins when present. `lua(<bean>)` resolves a bean exported as
  `gateway.FilterWrapper` (a one-method `Wrap(next) handler` seam). Both stay
  decoupled from the modules they admit.
* **Lua filter** — `starter-gateway/luafilter` is a plain library that runs a
  Lua script as an HTTP middleware. The application builds one with
  `luafilter.New(script)`, exports it as the `FilterWrapper` bean a route's
  `lua(<bean>)` names, and closes it through the bean's `Destroy`; the
  [example](examples/basic/main.go) guards its `admin` route this way.

## Design Notes

* **Routes compile in the route table's `Init`, after field injection.** The
  `FilterWrapper` map is only populated after construction, so compilation waits
  for the bean's `Init` hook (after field injection, before servers start); a bad
  route fails startup there, whether or not `spring.gateway.server.addr` is set.
* **The route map's default must be empty.** Write `${routes:=}`, never
  `${routes:={}}` — the bind layer rejects a non-empty map default.
* **`lb://` rides the shared client-side stack.** Discovery and load balancing
  come from `cloud/discovery` + `cloud/governance/dataplane/outbound/loadbalance`, so mesh mode degrades them
  centrally with no gateway-side branching.
