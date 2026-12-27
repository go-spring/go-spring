# starter-elasticsearch Usage — Reference

Detailed usage reference. Overview: [README.md](README.md). All behavior claims are verified
against the starter source (`starter.go`, `config.go`, `client.go`, `driver.go`,
`health.go`, `resilience_test.go`) and the runnable examples
([examples/basic/](examples/basic/) — self-asserting smoke; [example-otel/](example-otel/),
[example-cloudnative/](example-cloudnative/), [examples/governance/source.go](examples/governance/source.go)). Elasticsearch
semantics and the go-elasticsearch v8 API are
[the client's own documentation](https://www.elastic.co/guide/en/elasticsearch/client/go-api/current/index.html)
— everything below is go-spring's increment.

**Activation**: any `spring.elasticsearch.*` key (the module is `gs.Module(gs.OnProperty("spring.elasticsearch"))`,
a prefix check). The `spring.elasticsearch` prefix names the implementation, so every
`spring.elasticsearch.<name>` entry is an instance and creates one
`*StarterElasticsearch.Client` bean named `<name>`, plus a health indicator named
`elasticsearch:<name>`. There is no `backend` discriminator.

---

## 1. Complete worked project

One service with a direct instance, a discovery-backed instance, and actuator + otel wired in.
File tree (mirrors examples/basic/ + example-otel/): `go.mod`, `main.go`, `discovery.go`,
`service.go`, `conf/app.properties`.


**go.mod** (deps that matter — versions as in examples/basic/go.mod):

```
require (
    github.com/elastic/go-elasticsearch/v8 v8.19.6
    go-spring.org/spring               v1.3.x
    go-spring.org/starter-elasticsearch latest
    go-spring.org/starter-actuator     latest   // optional: readiness on :9370
    go-spring.org/starter-otel         latest   // optional: real trace/metric export
)
```

**main.go**:

```go
package main

import (
    "go-spring.org/spring/gs"
    _ "go-spring.org/starter-actuator"
    _ "go-spring.org/starter-otel"
    "go-spring.org/starter-elasticsearch"
    _ "demo/service"
)

func main() { gs.Run() }
```

**discovery.go** — registers the backend a `service-name` instance resolves through (a real
deployment points Consul/Nacos/k8s here; see examples/basic/discovery.go):

```go
package main

import "go-spring.org/cloud/discovery"

func init() {
    gs.Provide(func() (discovery.Discovery, error) {
        return discovery.NewStaticDiscovery(    discovery.Endpoint{Addr: "127.0.0.1:9200", Healthy: true}), nil
    }).Name("default")
}
```

**service.go** — inject the wrapper, run real index/get/search operations:

```go
package service

import (
    "context"
    "strings"

    "go-spring.org/spring/gs"
    "go-spring.org/starter-elasticsearch"
)

const indexName = "demo-docs"

type Service struct {
    // Always the wrapper type *StarterElasticsearch.Client. It embeds the raw
    // *elasticsearch.Client, so the API tree (Index/Get/Search/Info, ...) and
    // the lifecycle methods are all promoted.
    Main *StarterElasticsearch.Client `autowire:"main"`
    Disc *StarterElasticsearch.Client `autowire:"disc"` // discovery-resolved nodes
}

func init() {
    gs.Provide(func(s *Service) gs.Runner {
        return func(ctx context.Context) {
            // Readiness probe: one Info request against the cluster.
            if err := StarterElasticsearch.HealthCheck(ctx, s.Main); err != nil {
                panic(err) // unreachable cluster — fail loudly
            }
            body := `{"title":"hello","views":1}`
            _, _ = s.Main.Index(indexName, strings.NewReader(body),
                s.Main.Index.WithDocumentID("1"), s.Main.Index.WithRefresh("true"))
        }
    }).As[gs.Rooter]()
}
```

**conf/app.properties** — the complete surface actually used above (style copied from
examples/basic/conf/app.properties + example-otel/conf/app.properties):

```properties
# --- direct instance --------------------------------------------------------
spring.elasticsearch.main.addresses=http://127.0.0.1:9200

# --- discovery-backed instance ---------------------------------------------
# `addresses` is required by validation even when service-name overrides it —
# the dummy below is deliberately non-resolvable to prove discovery wins.
spring.elasticsearch.disc.addresses=http://nonexistent.invalid:9200
spring.elasticsearch.disc.service-name=es-cluster
spring.elasticsearch.disc.discovery-scheme=http

# --- actuator + otel (example-otel style) ----------------------------------
spring.actuator.addr=:9370
spring.observability.service-name=demo
spring.observability.trace.exporter=otlp-grpc
spring.observability.trace.endpoint=127.0.0.1:4317
spring.observability.trace.insecure=true
spring.observability.metrics.exporter=prometheus
spring.observability.metrics.port=9464
spring.observability.metrics.path=/metrics
```

**Verify** (start ES first — see examples/basic/docker-compose.yml; ES 8.13 single-node, security off,
takes up to 120 s on first boot, and Jaeger via example-otel/docker-compose.yml if tracing):

```bash
go run .                          # boot fails fast if the cluster is unreachable (needs ping=true; off by default)
curl -s :9370/readyz | jq .       # components include elasticsearch:main and elasticsearch:disc
curl -s :9464/metrics | grep -E 'db.client.*elasticsearch'   # duration + in-flight gauges
curl "http://127.0.0.1:16686/api/traces?service=demo&limit=1" # spans in Jaeger (example-otel check)
grep _app_elasticsearch_access app.log | tail -3              # one record per request
```

---

## 2. Assembly & timing

### 2.1 Bean lifecycle

```
import starter-elasticsearch
  └─ gs.Module(OnProperty("spring.elasticsearch")) fires when any spring.elasticsearch.* key exists
        └─ conf.BindEach("${spring.elasticsearch}") → one Config per <name> entry
              (the prefix names the implementation; every entry is an instance)
              ├─ Provide(newClient, IndexArg(1, ValueArg(c)),
              │            IndexArg(2, TagArg(c.Driver))).Name(<name>)
              │      .Destroy((*Client).Destroy).Caller(1)
              └─ Provide health.Indicator named "elasticsearch:<name>"
                     .As[health.Indicator]()

gs.Run()
  ├─ ctor newClient:
  │    ├─ the entry's own ${discovery} label rides on the config (no family-wide
  │    │      fallback) and the ctor hands the injected *outbound.Runtime
  │    │      (variable center) to the driver
  │    ├─ the Driver bean the entry's ${driver} selects (the bundled DefaultDriver
  │    │      is always registered; an empty key = the single Driver bean in the
  │    │      container, valid only while it is the only one — once the app
  │    │      registers its own, leaving it empty is a "found 2 beans" boot error:
  │    │      spring.elasticsearch.<name>.driver = <bean-name> selects one, and
  │    │      naming a missing bean fails startup) → driver.CreateClient(ctx, name, c, center):
  │    │      when service-name set && !mesh.Enabled() the DRIVER resolves the backend
  │    │      itself — center.Discovery().Get(c.Discovery) — and reads its snapshot
  │    │      → "scheme://host:port" overrides c.Addresses
  │    │      (fails fast: no backend cited, or no endpoints for the service);
  │    │      DefaultDriver installs the dynamicTransport indirection and returns
  │    │      the *Client wrapper; NewClient fixes identity, derives the service
  │    │      label and sets exec = center.ExecutorFor("elasticsearch", service)
  │    │      (fault(governed executor); the governance center is required, so the
  │    │      injected resilience manager is always present),
  │    │      then installs the transport: declaration outermost, resilience inside;
  │    │      also builds and retains the raw probe client over the same base pool
  │    │      (picker-driven addressing, no executor) for HealthCheck
  │    └─ ping=true only: fail-fast probe HealthCheck(ctx, client) — one Info through
  │        the retained raw probe client (picker-driven addressing, no executor);
  │        failure releases the client (Destroy) and aborts boot
  ├─ readiness: indicator flips UP (runs the raw client.Info via HealthCheck)
  └─ SIGTERM → Destroy: exec.Close → client.Close
```

A dead cluster, or a service-name with no endpoints fails the boot — the process never reaches
"serving" with a broken ES connection.

### 2.2 The transport chain — exact order and why

Every request passes through the layers below. Order as built:

```
elasticsearch API (Index/Get/...)
  → elastictransport (its own retry loop pinned OFF: MaxRetries 0 / DisableRetry); it picks
      a connection from its pool only to fill in a starting URL
  → dynamicTransport (RWMutex indirection; until the wrapper swaps)
  → resilience roundTripper, with `operation` as its operation resolver: builds the call's
      identity (db.system/db.operation + URL path) at Execute entry — one declaration per
      call, covering every attempt; each attempt is rewritten onto the peer its round picked
          executor = emit(resilience(loadbalance(fault))): every ROUND picks a peer
          (excluding the peers this call already failed against) and settles it; the
          executor's emit layer (span + call-level and attempt-level duration histograms +
          outcome counter + access log per Execute) wraps the whole retry loop
  → http.DefaultTransport → network
```

Rationale (source comments, [client.go]):

- **The starter DECLARES, the resilience layer EMITS.** There is exactly one emitter on the
  chain. `operation` ([client.go]) turns the method + URL path into a `chain.Operation`; the
  round-tripper invokes it as the resolver at Execute entry, and the executor emits the one
  span, both duration histograms, the in-flight gauge and the access log.
- **The operation is built at Execute entry, not as a per-attempt base layer.** A factory
  nested inside the executor would run per attempt; the resolver is read once per call, so
  the emitted call covers every attempt, retries included.
- **Addressing rides the executor, and the round-tripper dials the picked peer.** The library's
  pool only supplies a starting URL; the resilience round-tripper rewrites each attempt onto
  the peer the round picked (the peer `chain.Run` hands its closure), so a retry re-picks and
  can land on another node — the same seam every other outbound client uses. Selection is a
  governed `loadbalance.Chain` for a discovery-routed entry and a static pool for a fixed
  address list; a Cloud ID leaves selection to the library. This is why the library's own
  retry is pinned off: the governance retry is the only retry, and it is the layer that
  re-addresses.
- **The elastic transport's own OTel instrumentation is NOT enabled.**
  `elasticsearch.Config.Instrumentation` used to carry `NewOtelInstrumentation`, which opened a
  call-level client span per request from the esapi layer — a second span for the same call,
  duplicating the one the resilience layer now emits. It is removed so the resilience layer
  stays the single emitter. (The same call as starter-redigo, where redisotel's per-command
  span was dropped and only its non-per-call pool metrics kept; here the instrumentation is
  per-call only, so nothing of it remains.)
- **dynamicTransport instead of a fixed transport**: the ES transport is fixed at construction
  and cannot be swapped on the client afterwards; the indirection keeps the resilience policy
  hot-reloadable (Dync) even though the transport instance is not. The slot
  is guarded by RWMutex, not atomic.Value, because the active round-tripper is one of several
  distinct concrete types — the atomic.Value version panicked on the second Swap, which is
  exactly what resilience_test.go pins as a regression test.
- **Custom drivers may install none of this**: only clients built by DefaultDriver are handed
  a dynamicTransport; a custom driver's own transport silently bypasses the swap — the
  declaration and resilience layers are then unavailable for that instance.

### 2.3 One request through the chain: `Search` with a match query

1. The generated API builds `POST /demo-docs/_search` and hands it to the transport chain.
2. elastictransport picks a connection from its pool only to fill in a starting URL (its own
   retry is pinned off) and hands the request to dynamicTransport.
3. The resilience executor opens a round: the addressing layer picks a peer (excluding the
   peers this call already failed against), the round-tripper rewrites `URL.Host` onto it, and
   the `operation` resolver names the call at Execute entry — the span name and `db.statement`
   are `POST /demo-docs/_search` (its URL path), `db.operation` is `POST` (the bounded part),
   `db.system` is `elasticsearch` [client.go].
4. The resilience executor asks for a permit scoped to the service label, e.g.
   `elasticsearch:es-cluster` or `elasticsearch:http://127.0.0.1:9200` (first address;
   derived via `label.ServiceLabel` in `NewClient`) — per cluster, not per request.
   The resilience manager is required — the container always supplies it; no unmanaged fallback.
5. On completion the executor emits the one span, the call-level and attempt-level duration
   histograms and the access log. The caller sees exactly what plain go-elasticsearch returns —
   including 4xx `res.IsError()` bodies; only transport-level errors (5xx are mapped to a
   breaker-tripping, retryable error by the resilience round-tripper,
   cloud/governance/dataplane/outbound/resilience/roundtripper.go:99-104).

**Pass a context on every call.** It carries the call's cancellation and deadline, and the
operation span the resilience layer opens inherits it — `HealthCheck` and the health indicator
always pass one explicitly [starter.go, health.go]; user code should use
`es.Search.WithContext(ctx)` etc.

### 2.4 Discovery addressing — the governed chain, seeded at boot

When `service-name` is set and mesh mode is off, the driver resolves the discovery backend the
entry's `${discovery}` label names and bakes the endpoint snapshot into `c.Addresses`
[driver.go]. That read is the **fail-fast gate and the library's seed**: an unreachable or
empty service fails at construction, and the library still needs at least one URL to build a
request.

Runtime addressing is the same governed seam every other outbound client uses: `NewClient`
arms a `loadbalance.Chain` over the same resolver [client.go], and every round picks a peer —
a DNS/registry change (a node joining or leaving, or a whole cluster's addresses being
republished) reaches the wire on the next round, no restart required. A failed peer is
excluded from the remaining rounds of that call, so a retry lands elsewhere. If the registry
hiccups, the chain keeps its last good endpoint set rather than black-holing traffic that a
moment ago worked.

With static `addresses` the same machinery runs as a fixed `loadbalance.Pool`: rounds and
failover exclusion still apply, but a fixed set never suspends. In mesh mode the sidecar owns
discovery+LB and the static Addresses (or CloudID) are used unchanged.

---

## 3. Per-key behavior reference

All keys live under `spring.elasticsearch.<name>.` — every entry is an instance, bound
directly via `conf.BindEach` (the prefix names the implementation; there is no `backend`
discriminator). There are no observability keys — observation is unconditional (see §3.4).

### 3.1 Addressing & discovery

| Key | Type | Default | Behavior / interactions | Misconfiguration consequence |
|-----|------|---------|-------------------------|------------------------------|
| `driver` | string | — | Names the `Driver` bean that assembles the client. Empty inherits `spring.elasticsearch.default-driver`; when that is empty too, the single `Driver` bean in the container — fine while the bundled `DefaultDriver` is the only one; once the application registers its own `Driver`, an empty key is an ambiguity error, so name the bean to use. | Naming a missing bean → startup error. Several `Driver` beans and the key left empty → startup ambiguity error (`found 2 beans for tag "" and type ...`). |
| `spring.elasticsearch.default-driver` | string | — | Family-level key beside the entries (an instance cannot be named `default-driver`): the Driver bean every entry with an empty `driver` is built through. Set it once in the organization's baseline instead of on every entry; an entry's own `driver` overrides. | Typo → the first entry that inherits it fails at boot. A map under this key → boot error. |
| `addresses` | list | — | Node URLs, e.g. `http://127.0.0.1:9200` (comma-separated), selected by a static pool with per-round failover exclusion. One of `addresses`/`cloud-id`/`service-name` is required. When `service-name` is set its resolved snapshot replaces this list; when `cloud-id` is set this list is ignored (client-side precedence). | None of the three set → boot error "one of addresses, cloud-id or service-name is required"; wrong address → error on first use (or boot error "failed to reach elasticsearch cluster" when `ping=true`). |
| `service-name` | string | — | Route through a registered discovery backend: resolved at boot to seed the client and fail fast, then every retry round picks a live endpoint from the governed loadbalance chain; overrides `addresses`. Ignored in mesh mode. ⚠ Pairs with `scheme`/`discovery`/`discovery-scheme`. | Service has no endpoints at boot → boot error `discovery %q returned no endpoints`; a registry read failure at runtime keeps the last good endpoint set. |
| `scheme` | string | — | Narrows discovery to endpoints of one transport scheme. Only consulted when `service-name` is set. | — |
| `discovery` | string | — | Which registered discovery backend resolves `service-name`. Cited by the entry itself; there is no family-wide fallback. | Unset or an unregistered name while service-name is set → boot error. |
| `discovery-scheme` | string | `http` | URL scheme stamped onto discovered `host:port` endpoints (`http`/`https`). | Wrong scheme → first probe (or first request) fails. |
| `ping` | bool | `false` | Startup connectivity probe: when true the ctor runs `HealthCheck` (an `Info`) once and fails the boot if it errors, restoring fail-fast. Off by default so a cluster that is not up yet does not block startup. | `ping=true` against a down cluster → boot error "failed to reach elasticsearch cluster". |
| `ping-timeout` | duration | `1500ms` | Budget of the `ping` startup probe: one dial, TLS handshake, auth and a trivial request. Raise it only for a genuinely slow handshake; a server that is not up yet is a reason to leave `ping` off. | Too small → boot fails on a slow handshake; huge → slow boot when the server is down. |
| `health` | bool | `true` | Whether this instance contributes a `health.Indicator` (name `elasticsearch:<name>`) for the actuator's readiness/startup probes. Set false to keep the instance out of the aggregated health report. | `health=false` → no `elasticsearch:<name>` component in `/readyz`. |
| `cloud-id` | string | — | Elastic Cloud deployment ID; when set the client prefers it over `addresses`. | — |

### 3.2 Auth & TLS

| Key | Type | Default | Behavior / interactions | Misconfiguration consequence |
|-----|------|---------|-------------------------|------------------------------|
| `username` / `password` | string | — | HTTP Basic auth. | Wrong → boot error at the startup Info probe. |
| `api-key` | string | — | Base64 API key; takes precedence over username/password when set. | Combined with basic auth → API key silently wins. |
| `service-token` | string | — | Service-account token auth. | — |
| `certificate-fingerprint` | string | — | SHA256 hex of the CA cert — pins self-signed HTTPS without a CA file. ⚠ Requires `https://` addresses (or CloudID); there is **no `tls.*` block** in this starter. | Mismatched fingerprint → TLS error at boot. |

### 3.3 Transport behavior

| Key | Type | Default | Behavior / interactions | Misconfiguration consequence |
|-----|------|---------|-------------------------|------------------------------|
| `max-retries` | int | 3 | elastictransport retry count. ⚠ Interacts with the governance executor's retry (`spring.governance.client.resilience.max-retries`) — two stacked retry loops multiply attempts and latency. | Large + governance retry → multiplied attempts. |
| `disable-retry` | bool | false | Disables the client retry loop entirely. | — |
| `compress-request-body` | bool | false | gzip request bodies. | — |
| `enable-metrics` | bool | true | Client's built-in elastictransport metrics switch (⚠ schema.json wrongly says default false — code is the truth). | — |
| `enable-debug-logger` | bool | false | elastictransport debug logging. | On → very chatty logs incl. request/response bodies. |

### 3.4 Instrumentation

There are **no instrumentation config keys** (no level, no skip list): the starter DECLARES
each request's identity unconditionally ([client.go]), and the resilience layer EMITS every
signal from that declaration. All ride the OTel globals starter-otel installs
(`spring.observability.*`).

---

## 4. Verification & fault drills

### 4.1 Health via actuator

```bash
curl -s :9370/readyz | jq .           # components include "elasticsearch:main"
docker stop starter-elasticsearch     # indicator runs client.Info → component flips DOWN
curl -s :9370/readyz                  # 503 OUT_OF_SERVICE
docker start starter-elasticsearch
```

### 4.2 What observability actually emits

- **Metrics** (OTel, via starter-otel's globals), emitted by the resilience layer: the
  call-level `db.client.operation.duration` and attempt-level `db.client.attempt.duration`
  histograms plus the in-flight `db.client.active_requests` gauge — attributes
  `db.system=elasticsearch`, `db.operation=<METHOD>` (bounded), `status` = ok/error, none
  of them carrying the URL path. The same layer emits the `resilience.client.calls` counter
  with `status` ∈ {ok, error}, plus a total `resilience.error_type` ∈ {rate_limited,
  circuit_open, bulkhead_full, retry_exceeded, no_endpoints, call_timeout, connect_failed,
  resource_exhausted, context_canceled, unknown}.
- **Spans**: one span per request, opened by the resilience layer (internal kind), named like
  `POST /demo-docs/_search`, with `db.system`/`db.operation` attributes plus `db.statement` =
  the URL path. Verify: `curl "http://127.0.0.1:16686/api/traces?service=demo&limit=1"`
  and grep for `data":[{` (same check as example-otel's self-test).
- **Access log**: one line per request, written by the resilience layer under tag
  `_app_elasticsearch_access` (`log.RegisterAppTag("elasticsearch", "access")`) at native
  levels — error → Warn; success with the captured URL path (truncated to 512 bytes) → Debug;
  plain success → Info.

```bash
curl -s "127.0.0.1:9090/search" >/dev/null  # or drive via the app
curl -s :9464/metrics | grep -E 'db.client.operation.duration|active_requests'
grep _app_elasticsearch_access app.log | tail -1
```

### 4.3 Resilience / fault drill (examples/governance/source.go style)

```properties
# NOTE: governance RULES go in conf/{timeoutretry,breaker,ratelimit}.properties, wired by the examples/governance/source.go (see cloud/governance/controlplane/source's USAGE).
spring.resilience.driver=default
spring.governance.client.resilience.rate-limit=5          # burst > 5 concurrent → ErrRateLimited rejections
spring.governance.client.resilience.error-threshold=20
spring.governance.client.resilience.open-duration=5s
# spring.fault.client.rules[0].service=elasticsearch:http://127.0.0.1:9200
# spring.fault.client.rules[0].rate=0.5      # a rule with a rate (+ error=timeout) sets fire; no such rule = inert
```

Run [examples/governance/source.go](examples/governance/source.go) (`go run . -concurrency=16 -duration=5s`): the printed
error breakdown shows rate-limited / circuit-open outcomes; the resilience outcome counter and
breaker state-change log lines appear without restart. Policy is hot-reloadable (Dync) — edit
spring.governance.* and the executor picks it up.

### 4.4 Discovery wiring

```properties
spring.elasticsearch.disc.addresses=http://nonexistent.invalid:9200  # dummy, overridden
spring.elasticsearch.disc.service-name=es-cluster
```

A successful boot + `HealthCheck` proves the addresses came from the discovery backend, not
config (examples/basic/ feature 5). Remember the resolution is one-shot: moving the instance later
requires a restart (§2.4).

### 4.5 Server-down behavior

- At boot: fail-fast when `ping=true` — process exits with "failed to reach elasticsearch
  cluster"; with the default `ping=false` the boot succeeds and the first request fails instead.
- At runtime: requests return transport errors through the full chain (span + access log +
  breaker counting); `/readyz` flips DOWN within one probe interval.

---

## 5. Troubleshooting

| Symptom | Likely cause | Fix |
|---------|--------------|-----|
| Boot fails "failed to reach elasticsearch cluster" | Unreachable address / wrong credentials / fingerprint mismatch / ES still booting (up to 120 s) | Fix connectivity; wait for `curl http://127.0.0.1:9200` to answer, restart. |
| Boot fails `discovery ... returned no endpoints` | service-name unknown to the backend, or backend not registered | Register the backend bean (a named discovery.Discovery bean) before gs.Run; check the service name. |
| Panic on a nil context inside a request | `http.Request.WithContext` panics on a nil context | Pass `WithContext(ctx)` on every call; never use the no-context API variant. |
| Boot fails on `addresses` validation though service-name is set | `addresses` is required unconditionally (`len($) > 0`) | Keep a dummy address (the examples/basic/'s pattern) — it is overridden. |
| No spans/metrics though code is correct | starter-otel not imported | The resilience layer's signals ride the OTel globals; import starter-otel and configure exporters. |
| No access log lines | log tag filtered by logger config | Check logger config for `_app_elasticsearch_access`. |
| Custom driver instance has no breaker/metrics | Only DefaultDriver installs dynamicTransport | Use DefaultDriver, or install the declaration+resilience transport yourself in the custom driver. |
| Retries seem multiplied | Client `max-retries` + governance `max-retries` both > 0 | Set one of them to 0 / disable-retry. |

## 6. Design Health

| Metric | Value |
|--------|-------|
| Config keys | 18 instance keys |
| Required | 1 (`addresses`, validated non-empty) |
| Quickstart external deps | 1 (Elasticsearch) |
| "Watch out" entries | 5 |

Design suspects (audit ledger; first three carried over from the previous doc):

- `addresses` silently ignored when `service-name` (or `cloud-id`) is set, yet still required
  by validation → the dummy-address pattern is a workaround, not a design (candidate: relax
  the expr when service-name/cloud-id present).
- No `tls.*` block unlike sibling starters — TLS lives in three different keys plus the URL
  scheme (`https://` addresses, `cloud-id`, `certificate-fingerprint`).
- Custom drivers silently lose the governance + resilience declaration transport swap — no warning, no hook.
- schema.json `enable-metrics` default (`false`) disagrees with the code (`true`) — schema is
  not generated, so it drifts.
- Health indicator is per instance (`health=false` opts out); the startup probe is opt-in
  (`ping=true`) — the `health`/`ping` pair replaces redigo's `health.enabled`/`startup-ping`.
