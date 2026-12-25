# starter-http-client

[English](README.md) | [中文](README_CN.md)

`starter-http-client` is the runtime half of Go-Spring's **declarative HTTP
client**. Declare a remote service as an interface in an IDL, generate the call
sites with [`gs-http-gen`](../../gs/gs-http-gen), and inject an assembled
`*http.Client` into the generated client. Service discovery, load balancing,
resilience and trace propagation are wired for you.

Go has no runtime proxy, so call sites are produced at build time by code
generation rather than reflection — same declarative experience, no runtime
magic. The generated code only imports stdlib (`net/http` + `httpclt`); this
starter supplies the transport it runs on.

## Installation

```bash
go get go-spring.org/starter-http-client
```

## How It Works

```
 generated Client (gs-http-gen)      starter-http-client
 ┌───────────────────────────┐       ┌──────────────────────────────────────┐
 │ Greet(ctx, req)           │       │ httpclt.DoRequest (process-global) =  │
 │   Target ─────────────────┼──────▶│   resilience → discovery+LB → trace  │
 └───────────────────────────┘       └──────────────────────────────────────┘
```

The generated `Client` holds only a `Target`. The starter assembles one
`http.RoundTripper` per configured target and installs them by replacing
`httpclt.DoRequest` (the single send seam of `stdlib/httpclt`) with a hook that
dispatches on the call's `Target`, so generated clients and imperative helpers
pick it up with zero wiring. The chain is
by [`starter-http-client/httpx`](httpx) from three composable stdlib
abstractions, all behind the single `http.RoundTripper` seam:

* [`discovery`](../../cloud/discovery) — when a `service-name` is set, a
  `Resolver` keeps a fresh endpoint snapshot;
* [`loadbalance`](../../cloud/governance/dataplane/outbound/loadbalance) — a `Pool` picks one live endpoint
  per request (any registered strategy, plus optional outlier suspension) and the
  transport rewrites the request host to it;
* [`resilience`](../../cloud/governance/dataplane/outbound/resilience) — an optional executor wraps the whole
  chain, so rate limiting, circuit breaking and retry protect every call.
  Because it sits *outside* the balancer, a retry re-picks a fresh endpoint and
  the breaker keys on the logical service name.

## Quick Start

### 1. Declare the interface and generate the client

Describe the remote call in an IDL (see [examples/load/wiring_test.go/idl/greet.idl](examples/load/wiring_test.go/idl/greet.idl))
and generate the Go client with `gs-http-gen --client`. The generated package
([examples/load/wiring_test.go/proto](examples/load/wiring_test.go/proto)) exposes a `Client` struct with a `Target` and
an `HTTPClient` field.

### 2. Import the starter and configure client instances

```go
import _ "go-spring.org/starter-http-client"
```

The `spring.http-client` prefix names the implementation, so every entry under it is
an instance and contributes a route to that process-wide transport; there is no
`backend` discriminator and no family-wide `default` bucket. Switching a call between
a direct address and a discovered service is a config-only change — the call site
never changes. See [examples/load/wiring_test.go/conf/app.properties](examples/load/wiring_test.go/conf/app.properties):

```properties
# Direct address — pinned to one host, no discovery.
spring.http-client.direct.addr=127.0.0.1:9471

# Service discovery + load balancing — routed by logical name. The LB strategy
# and endpoint suspension are governance rules too (see below), not keys here.
spring.http-client.discovered.service-name=greet-svc
spring.http-client.discovered.discovery=static

spring.http-client.guarded.addr=127.0.0.1:9473

# Resilience and endpoint selection are NOT configured here: policy lives under
# spring.governance.* in the governance rules document (the policy roots;
# conf/governance.properties is wired by the examples/load/wiring_test.go's source starter, source.go). Breaker trips
# after 2 consecutive failures:
#   spring.governance.client.resilience.error-threshold=2
#   spring.governance.client.resilience.open-duration=30s
```

### 3. Call

Generated clients take the target directly — nothing to inject; the installed
transport dispatches by target. See [examples/load/wiring_test.go/main.go](examples/load/wiring_test.go/main.go):

```go
client := &proto.Client{Target: "greet-svc"}
_, resp, err := client.Greet(ctx, &proto.GreetReq{Name: "Grace"})
```

## Core Features

The [main.go](examples/load/wiring_test.go/main.go) program starts three in-process backends
and asserts all four outcomes end to end:

* **Direct address** — the `direct` client is pinned to one backend.
* **Service discovery + load balancing** — the `discovered` client routes by
  service name and round-robins across instances (observed via the `servedBy`
  field flipping between them).
* **Resilience** — the `guarded` client points at a backend that always fails;
  after the error threshold the breaker opens and calls fast-fail with
  `resilience.ErrCircuitOpen` instead of hitting the network.
* **Trace propagation** — a client span injects a W3C `traceparent` header; the
  backend echoes it back, so the same `trace_id` is observable on both ends.

## Configuration

| Key | Default | Description |
| --- | --- | --- |
| `spring.http-client.<name>.addr` | — | Direct `host:port`, dialed when `service-name` is empty. An entry that also sets `service-name` routes through discovery and ignores `addr` (the starter warns); mesh mode reverses it. |
| `spring.http-client.<name>.service-name` | — | Logical name resolved through discovery — an addressing choice: whenever set (outside mesh mode) it routes the entry, and it is also the governance service label. |
| `spring.http-client.<name>.discovery` | — | Registered discovery backend name. Required when `service-name` routes (i.e. outside mesh mode). There is no family-wide fallback. |
| `spring.http-client.<name>.driver` | — | Names the Driver bean to assemble this entry through. Empty means the single `Driver` bean in the container — fine while the bundled `DefaultDriver` (always registered) is the only one; once the application registers its own `Driver`, an empty key is an ambiguity error, so name the bean to use. Embed `DefaultDriver` to add auth/metrics around the assembled transport, or replace it entirely with your own `httpx.NewTransport` call. |
| `spring.http-client.<name>.oauth2` | — | Names an `oauth2.TokenSource` bean (the registration id of a `spring.security.oauth2.client.registration.<id>` entry, exported under that name by `starter-oauth2-client`) whose token every call through this entry carries as a bearer credential; the token layer is the outermost one, so each retry of the transport beneath is a complete, authenticated request. Empty = no credential. |
| `spring.http-client.<name>.tls.enabled` | `false` | Turns the entry's TLS surface on (see the `tls.*` block: cert-file/key-file/ca-file/server-name/insecure-skip-verify). |

Resilience, fault injection and endpoint selection have **no keys here**: they
are per-service policy and live in the governance rules document (see
cloud/governance/controlplane/source's USAGE). The governance service label is `http:<service-name>`
whenever `service-name` is set — the label follows the routing identity — and
`http:<addr>` for an addr-only entry. Per-request timeout comes from
`spring.governance.client.resilience.timeout`; the load-balancing strategy and outlier
suspension come from `balancer` / `request-failures` / `suspend-for` on
the rule matching that label.

The starter fails fast at wiring time: at least one of `addr` / `service-name`
must be set (`config.go`), and `discovery` is mandatory when `service-name`
routes — applied by `starter-http-client/httpx`, which is where mesh mode is
consulted.

## Observability

Observability is built into [`starter-http-client/httpx`](httpx): the base
transport is [`otelhttp`](https://pkg.go.dev/go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp)-wrapped,
and an active resilience executor is wrapped with fault + observe (outcome-classified
metrics). Every outbound request
emits a client span and injects a W3C `traceparent` header through the
OpenTelemetry globals that [`starter-otel`](../starter-otel)
installs. Without `starter-otel` the globals are no-ops. This is the same
zero-config opt-in the other client starters use.

## Switching Resilience Backends

`resilience.driver=default` uses the bundled, zero-dependency implementation.
Switching to Sentinel is `driver=sentinel` plus a blank import of
[`starter-governance-sentinel`](../starter-governance-sentinel), with no code change.

## Imperative Calls

Generated clients are the form this starter targets; one-off calls go through
`stdlib/httpclt` directly (`httpclt.JSONResponse[T]` + an `httpclt.Metadata`
with `Target` set) — they dispatch through the same `httpclt.DoRequest` seam,
so they ride the exact same transport (discovery, load balancing, resilience,
tracing) with the same route key (addr or service name). Note the runtime
decodes with `jsonflow`, which matches field names strictly — plain struct
tags, no case folding.

## Design Notes

* **Retries need a replayable body.** The retry loop replays the request, so a
  body that supports only a single read (no `GetBody`) cannot be retried.
* **No default singleton.** Unlike a one-off `http.Client`, every client this
  starter builds is a named instance under `spring.http-client.<name>`;
  adding another is a pure-config change.
* **`Target` is a dispatch key, not a route.** A call's `Target` names the entry —
  its `service-name` when set, else its `addr` (the routing identity) — and the
  dispatch transport looks the assembled transport up by it; `httpx` owns where
  the request physically goes (a discovered endpoint or the fixed addr), so the
  `Target` never affects addressing beyond selecting the entry.
* **A refresh reclaims resources.** The transport is an `io.Closer`; the
  starter's destroy releases the discovery watch and the resilience executor
  behind it, so an instance removed at refresh time leaves no goroutine behind.

