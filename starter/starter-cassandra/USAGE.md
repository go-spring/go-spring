# starter-cassandra Usage — Reference

Detailed usage reference. Overview: [README.md](README.md). All behavior claims are verified
against the starter source (`starter.go`, `config.go`, `client.go`, `driver.go`,
`health.go`) and the runnable [examples/basic/](examples/basic/) (self-asserting smoke via
`examples/basic/check.sh`) — file:line spot-checks in brackets below. **CQL semantics and the gocql API
are [gocql's own documentation](https://pkg.go.dev/github.com/gocql/gocql)** (ScyllaDB speaks the
same native protocol, so one starter covers both [config.go:28-31]) — everything below is
go-spring's increment.

**Activation**: any `spring.cassandra` key (the module is `OnProperty("spring.cassandra")`, a
prefix check [starter.go:81]). The prefix names the implementation, so every
`spring.cassandra.<name>` entry is bound directly by `conf.BindEach` — no `backend`
discriminator. Each entry creates one
`*StarterCassandra.Client` bean named `<name>` (holding the `*gocql.Session` privately)
[starter.go:91-97], plus a health indicator named `cassandra:<name>` when `health` is true
[starter.go:102-108].

---

## 1. Complete worked project

Two instances against one cluster — every statement through the guarded `Query`/`Exec` path —
plus probes/metrics/tracing. File tree:

```
demo/
├── go.mod
├── main.go
├── service.go
└── conf/
    └── app.properties
```

**go.mod** (deps that matter — module names follow the examples/basic/'s go.mod layout):

```
require (
    github.com/gocql/gocql          latest   // pulled in by the starter
    go-spring.org/spring            v1.3.x
    go-spring.org/starter-cassandra latest
    go-spring.org/starter-actuator  latest   // optional: readiness + /metrics
    go-spring.org/starter-otel      latest   // optional: real trace/metric export
)
```

**main.go**:

```go
package main

import (
    "go-spring.org/spring/gs"
    _ "go-spring.org/starter-actuator"
    _ "go-spring.org/starter-cassandra"
    _ "go-spring.org/starter-otel"
    _ "demo/service"
)

func main() { gs.Run() }
```

**service.go** — inject the wrapper; both writes and reads ride the guarded path:

```go
package service

import (
    "context"

    "go-spring.org/starter-cassandra"
)

type Service struct {
    // Always the wrapper type *StarterCassandra.Client. The raw
    // *gocql.Session is package-private; Query/Bind and NewBatch return the
    // guarded wrappers, and the remaining session methods (Close,
    // SetConsistency, ...) are delegated explicitly.
    Main *StarterCassandra.Client `autowire:"a"`
    Raw  *StarterCassandra.Client `autowire:"b"` // second instance, same cluster
}

func (s *Service) Run(ctx context.Context) error {
    // Guarded: breaker/limiter/fault. The statement's identity is declared
    // here; the span/metric/access-log are emitted by the resilience layer.
    if err := s.Main.Exec(ctx, "INSERT INTO demo.greetings (id, message) VALUES (?, ?) IF NOT EXISTS",
        1, "hello"); err != nil {
        return err
    }
    // Equally guarded + declared: Client.Query returns the guarded wrapper
    // (§2.3) — Scan/Iter/ScanCAS/MapScan... all route through the executor.
    var msg string
    return s.Main.Query("SELECT message FROM demo.greetings WHERE id = 1").
        Scan(ctx, &msg)
}
```

**conf/app.properties** — the complete surface actually used above:

```properties
# --- instance "a": default consistency, auth off (matches the local container)
spring.cassandra.a.hosts=127.0.0.1
spring.cassandra.a.consistency=local-quorum

# --- instance "b": same cluster, keyspace preselected
spring.cassandra.b.hosts=127.0.0.1
spring.cassandra.b.keyspace=demo

# --- actuator + otel ------------------------------------------------------
spring.actuator.addr=:9370
spring.observability.service-name=demo
spring.observability.trace.exporter=otlp-grpc
spring.observability.trace.endpoint=127.0.0.1:4317
spring.observability.metrics.exporter=prometheus
```

**Verify** (start Cassandra first — `docker compose up -d` with the
[examples/basic/'s docker-compose.yml](examples/basic/docker-compose.yml), Cassandra 5, port 9042; boot is slow,
the examples/basic/'s check.sh waits up to 240s on `cqlsh -e "DESCRIBE CLUSTER"`):

```bash
go run .                          # boot fails if the cluster is unreachable (gocql connects in CreateSession)
curl -s :9370/readyz | jq .       # components include "cassandra:a", "cassandra:b"
curl -s :9370/metrics | grep -E 'db.client.(operation.duration|attempt.duration|active_requests)'
grep _app_cassandra_access app.log | tail -3   # one record per Exec call
docker exec -it cassandra-example cqlsh -e "SELECT * FROM demo.greetings"
```

---

## 2. Assembly & timing

### 2.1 Bean lifecycle

```
import starter-cassandra
  └─ gs.Module(OnProperty("spring.cassandra")) fires when any spring.cassandra key exists [starter.go:81]
        └─ conf.BindEach(p, "${spring.cassandra}", ...)
              → one Config per <name> entry
              ├─ Provide(newClient, gs.ContextArg(),
              │            gs.ValueArg(name),
              │            gs.ValueArg(c),
              │            gs.TagArg(c.Driver)).Name(<name>)
              │       (*outbound.Runtime is the 4th param, injected by type)
              │       .Destroy((*Client).Close) [starter.go:91-97]
              └─ when health=true, Provide health.Indicator named "cassandra:<name>",
                      injecting the client by name (TagArg) [starter.go:102-108]

gs.Run()
  ├─ ctor newClient [starter.go:132]:
  │     the Driver bean the entry resolves to:
  │     ${driver} on the entry, else spring.cassandra.default-driver, else the
  │     single Driver bean in the container (the bundled DefaultDriver is always
  │     registered [starter.go:71]; "single" holds only while it is the only one — once the app
  │     registers its own and neither key names one → "found 2 beans" boot error;
  │     a name that matches no bean fails startup)
  │     → driver.CreateClient(ctx, name, c, runtime) returns the *Client
  │       (session + identity + governance): NewClient sets
  │       exec = runtime.ExecutorFor("cassandra", serviceLabel, nil, cfg.TimeoutRetry)
  │       (serviceLabel prefers service-name, else hosts[0] [client.go:122-139]),
  │       composed by the injected *outbound.Runtime (observe, resilience and
  │       fault layers) — exec chain complete at construction
  ├─ ping=true only: fail-fast probe — newClient calls HealthCheck [starter.go:168-176], one system.local scan to the raw session
  ├─ readiness: indicator delegates to HealthCheck, which queries system.local [health.go:30-33]
  └─ SIGTERM → Close [client.go:197-201]: exec.Close → session.Close
```

There is no `Init` hook: `NewClient` fixes the client's identity and applies the
governance from `runtime` as part of driver assembly, so the bean is complete the moment `newClient`
returns. Because governance is applied inside the constructor — before the probe — a probe
failure tears down an already-governed client (`Close`) rather than leaking the executor.

An invalid consistency value is rejected by the binding expression, and an unreachable
cluster fails construction — the process never reaches "serving" with a dead Cassandra.

### 2.2 Fail-fast probe semantics

When `ping=true`, `newClient` ends with a one-shot probe — `HealthCheck` (`health.go:30-33`), the module's single health
implementation: on the raw session (`client.session`) it runs
`SELECT release_version FROM system.local` scanned into a throwaway string, invoked from
`newClient` at [starter.go:168-176] and bounded only by `ping-timeout` (`timeout` is the
governance budget and does not bound the probe). The Actuator indicator's probe delegates to the same `HealthCheck`. The probe goes to the raw session on purpose — it is a connectivity check, not
business traffic, so it opens no span and spends no limiter/breaker budget. On failure the client
is destroyed and the boot aborts with `failed to reach cassandra cluster 127.0.0.1`
(or `failed to reach cassandra service <name>` when routed through discovery; no brackets). The probe verifies protocol version,
auth, and cluster state in one round trip — the same query the health indicator uses at runtime.
There is no retry, and the probe is opt-in: only an instance with `ping=true` runs it. It
does not make boot connectivity optional — gocql connects and discovers the protocol in
`CreateSession` using its default 11s connect timeout (a configured `connect-timeout` is
mapped statically onto gocql's `ConnectTimeout` by the starter), so an unreachable cluster
fails or delays construction regardless. `ping=true` adds this explicit, starter-owned
`HealthCheck` bounded by `ping-timeout` on top of that.

### 2.3 What IS and IS NOT instrumented — per-operation walkthrough

gocql exposes no reject-capable middleware, so the guard rides
the query object itself: `Client.Query`/`Client.Bind` mirror the raw session methods and
return a guarded `*Query` builder [query.go] whose execution methods run through a per-query
chain — guarded layer (`GuardQuery`, builds the identity and runs the executor) over raw
adapter (`RawQuery`, executes the builder's current statement). `Client.Exec` is a
thin alias over that builder (`Query(stmt, values...).Exec(ctx)` as a shortcut).
Every statement execution method — `Exec`, `Iter`, `Scan`, `ScanCAS`, `MapScan`, `MapScanCAS` —
is guarded+declared with no opt-in at the call site. A driver customizes execution through
`Client.SetQueryWrapper` / `Client.SetBatchWrapper` after the client is assembled: each wrapper
receives the default chain head and must return a layer that delegates down to it, so the
executor still runs underneath.

`Client.Exec(ctx, stmt, values...)` / `Client.Query(...).Exec(ctx)` [client.go, query.go]:

1. `GuardQuery` builds the statement's identity (`chain.DBOp`): span name `exec`,
   the `db.system`/`db.operation` labels, and the bounded `db.statement` detail (truncated to
   512 bytes). The operation is passed **explicitly** to the executor, not carried on the ctx.
2. `GuardQuery` then asks the governance executor for a permit — limiter/
   breaker scoped to the service label `cassandra:<service-name>` when the entry
   resolves through discovery, otherwise `cassandra:<hosts[0]>` (per instance
   [client.go:122-139]). On rejection the statement is **never attempted**.
   The resilience manager is required — the container always supplies it, so a client is
   never assembled without governance: there is no unmanaged/observe-only fallback.
3. The driver statement executes with the call's ctx (via the wrapper's private
   `*gocql.Query`) — prepared-statement caching and the instance's default consistency; the
   driver's own retry policy is left unset, because retries belong to the governance layer.
   Whether the governance layer may retry is decided by the wrapper per terminal: read terminals
   (`Iter`/`Scan`/`MapScan`) follow the configured policy; `Exec` writes are never retried
   unless explicitly marked `Idempotent(true)`; CAS (`ScanCAS`/`MapScanCAS`) and batches are
   never retried.
4. Once the call returns, the observe layer (`observe.WrapClientExecutor`, the single emitter on
   the chain) records the call-level duration histogram, emits the attempt-level
   `db.client.attempt.duration` per try, balances the in-flight gauge, ends the span, and writes
   the access-log line (ok/error status; errors keep gocql's error verbatim — there is no
   nil-as-success carve-out here). Span/metric are no-ops without starter-otel's globals; the
   access log always emits.

Batches (`Client.NewBatch(...).Query(...).Exec(ctx)` / `ExecCAS` / `MapExecCAS`) ride the same
executor as one governed call: op `batch`, empty statement (a batch is several statements and no
single text identifies it), the per-round context staged on a copy of the driver batch. The
batch is a curated handle like `Query`: its driver batch is private, its configurators
(`Consistency`, `SerialConsistency`, `WithTimestamp`) each return the wrapper, and a custom
layer is configured once on the client (`Client.SetBatchWrapper`, a
`func(InnerBatch) InnerBatch`) and applied to every batch chain that client assembles — the
chain itself is private and cannot be replaced afterwards. The wrapper's configurators (`Consistency`,
`SerialConsistency`, `PageSize`, `PageState`, `WithTimestamp`, `Idempotent`) each return the
wrapper, so a chained statement stays guarded. `Idempotent(true)` is the switch that allows the
governance layer to retry `Exec`; batches have no idempotency switch and none of their terminals
are retried. Nothing beyond that curated set is forwarded and
the driver statement is private: there is no ungoverned escape hatch.

`Iter` returns `(*Iterator, error)`: the first page goes through the chain like any statement,
and the iterator fetches every further page as its OWN chain call — gocql's auto-paging is
switched off (`PageState`), so no page issues an ungoverned background request. Paging is
therefore fully covered: one limiter charge, breaker sample, retry (page reads are idempotent),
timeout and span/metrics per page. A governance rejection of the first page yields a nil
iterator plus the error; a later page's failure surfaces from `Scan` (false) and `Close`. The
`*Iterator` surface is `Scan`/`Close`/`Columns`/`NumRows`, and the ctx given to `Iter` governs
the whole stream. The iterator `ExecCAS` returns remains a raw driver page: CAS is a single
response, not a stream.
Reads, writes and batches all get breaker/limiter/metrics/access-log as long as they start from
`Client.Query`/`Client.Bind`/`Client.Exec`/`Client.NewBatch`.

Layer order on `Exec` (outside-in): observe layer (`observe.WrapClientExecutor`: the statement's
span, the call/attempt histograms, the outcome counters and the access log — it reads the
operation the guard declared) → resilience executor (`resilience.Manager.Wrap`: limiter/breaker/
retry core, receiving the instance's static `TimeoutRetry` baseline) → fault injector
(`fault.Manager.WrapClientExecutor`; cassandra passes a nil picker) → gocql. The fault injector
wraps the operation fn that core runs, so injected faults and breaker rejections both flow
through retry/breaker/timeout and are counted and logged.

### 2.4 Driver seam

`Driver.CreateClient(ctx, name string, Config, runtime *outbound.Runtime) (*Client, error)` owns full session
assembly — hosts, proxy address translation, PasswordAuthenticator, consistency, CQL version, TLS [driver.go:86-153] —
and applies the governance from `runtime` while building, returning the exported `*Client` wrapper complete
(identity and governance both fixed via `NewClient` [driver.go:148-153]); only the startup probe stays in
the starter's lifecycle (`newClient`). The bundled `DefaultDriver` sets `HostSelectionPolicy` to
`TokenAwareHostPolicy(RoundRobinHostPolicy())` (token-aware with a RoundRobin fallback);
a custom Driver may replace it. Session
assembly is a **container bean**: the starter registers its bundled `DefaultDriver` (`starter.go:71`)
unconditionally — nothing is optional and nothing falls back to it. A company or umbrella starter
may provide its own `Driver` bean too (a `gs.Provide(func() StarterCassandra.Driver{...})`, so it
can inject config bound from the properties file at wiring time); it must give that bean a name
(`.Name("scylla")`) and says which entries are built through it with config, in two
places: `spring.cassandra.default-driver=scylla` applies to every entry whose own `driver` is
empty — the one-line form for "all our Cassandra clients use our driver", typically shipped in
the organization's baseline config — and `spring.cassandra.<name>.driver` overrides it for one
entry (`driver=DefaultDriver` opts back into the bundled implementation). With both keys
empty, the single `Driver` bean in the container is used, so it is an ambiguity error once the
application's bean coexists with the bundled one — the container never picks one on the user's
behalf. The inheritance is the `driver` tag's own default (`${driver:=${spring.cassandra.default-driver:=}}`),
so the binder resolves it and nothing in the starter does; the startup log prints the
entry's `driver` as bound, for every instance.

---

## 3. Per-key behavior reference

All keys live under `spring.cassandra.<name>.`. The prefix names the implementation; every
entry is an instance, bound per instance via `conf.BindEach` (the ctor's `Config` arg), NOT the
absolute-property starter-Pool rule. There is no `backend` discriminator.

### 3.1 Connection & session

| Key | Type | Default | Behavior / interactions | Misconfiguration consequence |
|-----|------|---------|-------------------------|------------------------------|
| `driver` | string | `""` | Names the Driver bean to assemble this instance through. Empty falls back to `spring.cassandra.default-driver`; when that is empty too, the single `Driver` bean in the container — fine while the bundled `DefaultDriver` is the only one; once the application registers its own `Driver`, an empty key is an ambiguity error, so name the bean to use. | Typo → boot error. Several `Driver` beans and both keys empty → startup ambiguity error (`found 2 beans for tag "" and type ...`). |
| `spring.cassandra.default-driver` | string | `""` | Family-level key beside the entries (an instance cannot be named `default-driver`): the Driver bean every entry with an empty `driver` is built through. Set it once in the organization's baseline instead of on every entry. | Typo → the first entry that inherits it fails at boot. A map under this key → boot error (`not a simple value`). |
| `service-name` | string | `""` | Routes the entry through in-process service discovery: resolved at construction into the session's contact points (only disabled endpoints are skipped; health and weight belong to the gocql ring); gocql then owns topology from gossip. This is seed resolution, not load balancing: direct-mode contact points are fixed at construction and node churn is the ring's business; a changing entry address is proxy mode's job. There the entry is re-resolved on every topology refresh. Mesh mode ignores it (the sidecar owns discovery). | Set alongside a discovery backend that does not exist, or resolving no eligible endpoint → boot error. |
| `discovery` | string | `""` | Bean name of the discovery backend that resolves `service-name` (registered by a discovery starter, e.g. `static`). Required when `service-name` is set; there is no family-wide fallback. | `service-name` set without it → boot error. |
| `scheme` | string | `""` | Narrows discovery to endpoints of one transport scheme (e.g. `tls`). Only consulted when `service-name` is set. | Scheme matches no endpoint → resolves empty → boot error. |
| `hosts` | list | — | Initial contact points; entries may carry `:port` (a missing port uses `port`); the driver discovers the rest of the cluster from these. Required unless `service-name` is set (with both, discovery wins and `hosts` is ignored with a warning; in mesh mode the reverse). | Neither source set → bind validation error at boot. |
| `port` | int | `9042` | Port for entries that omit one, in both `hosts` and the proxy entry; handed to gocql's `ClusterConfig.Port`. An explicit `host:port` always wins. | Outside 1..65535 → bind error. |
| `proxy` | bool | `false` | Declares that the single contact point is a proxy (VIP/gateway/Stargate), not a node: every address gocql discovers through gossip is rewritten to it. Static, never changes at runtime. Exactly one contact point is required — one `hosts` entry or one resolved endpoint. The entry is re-resolved on every topology refresh — a discovery snapshot read, or a DNS name through the `proxy-dns-ttl` cache (no per-host lookup fan-out) — so a runtime change converges without rebuilding the session. Node selection follows the Driver's `HostSelectionPolicy` (token-aware with a RoundRobin fallback by default); proxy mode does not change the policy. |
| `proxy-dns-ttl` | duration | `30s` | TTL of a resolved proxy NAME; bounds both DNS load per refresh and how fast a DNS switch converges. The discovery source is not cached here — its freshness belongs to the backend. `0` disables caching (re-resolve on every translation). | Negative → bind error. |
| `proxy-resolve-timeout` | duration | `1s` | Budget of one proxy-entry resolution (DNS lookup or discovery snapshot read). Runs on gocql's topology refresh, never on the statement path. | `0` or negative → bind error. | More than one contact point in proxy mode → boot error. |
| `keyspace` | string | — | Default keyspace for the session. Leave empty to connect without one (e.g. to run `CREATE KEYSPACE` first). | Wrong name → every keyed statement errors "Keyspace … does not exist". |
| `username` / `password` | string | — | Both set → `gocql.PasswordAuthenticator` ([driver.go:104-106]); both empty → no auth. ⚠ Pairing enforced: exactly one set → boot error "username and password must be set together" ([config.go:184-195]). | Only one set → boot error. |
| `consistency` | string | `local-quorum` | Default consistency for the session; bound by an expr that exact-matches the enum `any\|one\|two\|three\|quorum\|all\|local-quorum\|each-quorum\|local-one` ([config.go:130]), with no kebab/camel variants; valid values map to gocql constants in `parseConsistency` ([driver.go:207-231]). | Typo → bind validation error naming the allowed values (never reaches the driver's `unknown consistency` branch). |
| `timeout` | duration | `0` | Governance budget: wall time of one governed call (retries and backoff included), passed to gocql as the ctx deadline; `0` adopts the conservative 3s floor. Actual queries are also capped by gocql's own default 11s query timer (a budget shorter than 11s wins); this budget does not apply to the `ping` probe. | Too low → slow queries fail at the governance budget. |
| `connect-timeout` | duration | `0` | Governance connect budget for clients whose dial site reads the round ctx. gocql's dial does not read `RoundFrom`, so when it is `> 0` `DefaultDriver` maps it statically onto `cfg.ConnectTimeout`, bounding gocql's session setup and later dial/reconnect connection establishment; `0` leaves gocql's default 11s (the conservative 1s governance floor for `0` does not affect gocql's dial). | `> 0` bounds gocql connection setup with that value (too small → boot fails on a slow handshake); `0` keeps gocql's default 11s. |
| `retry.max-retries` | int | `0` | Extra attempts after the first failure; `0` means no retry; applies only to retry-eligible calls (read queries, `Idempotent(true)` `Exec`). | — |
| `retry.initial-interval` | duration | `0` | Backoff before the first retry; `0` disables backoff. | — |
| `retry.multiplier` | float | `0` | Exponential growth factor of the backoff; `0` and `1` both mean a constant interval. | — |
| `retry.max-interval` | duration | `0` | Upper cap on the grown backoff; `0` means no cap. | — |
| `retry.randomization-factor` | float | `0` | Jitter fraction in `[0,1)`; `0` means no jitter. | — |
| `retry.retry-budget` | int | `0` | Cap on retry attempts in flight for one executor; `0` means unlimited. | — |
| `cql-version` | string | `3.0.0` | CQL dialect version passed to gocql. | Mismatch vs server → handshake errors. |
| `tls.enabled` | bool | false | Gates the whole `tls.*` group; maps onto `gocql.SslOptions` [driver.go:132-143]. | — |
| `tls.ca-file` | string | — | CA path (`CaPath`). ⚠ Required for verification unless `insecure-skip-verify=true`. | Missing CA + verification on → handshake failure at boot. |
| `tls.cert-file` / `tls.key-file` | string | — | Client cert/key paths (mutual TLS). ⚠ Both together. | One-sided → handshake failure. |
| `tls.server-name` | string | — | SNI/verification name when it differs from the host. | Verification fails on IP+differing cert CN. |
| `tls.insecure-skip-verify` | bool | false | Skips host verification (`EnableHostVerification = !value`, [driver.go:141]). | true in prod = MITM-open TLS. |
| `ping` | bool | `false` | Explicit startup connectivity probe: when true the ctor scans `system.local` once (`HealthCheck`) and fails the boot if unreachable. Off by default, but gocql's session construction already connects and discovers the protocol; `ping` adds a bounded, starter-owned probe on top of that. | `ping=true` against a down cluster → boot error "failed to reach cassandra cluster …". |
| `ping-timeout` | duration | `1500ms` | Budget of the `ping` startup probe: a TLS handshake, auth and a trivial request. Raise it only for a genuinely slow handshake; the probe is bounded by this key only (`timeout` does not bound it), and it does not widen gocql's own connect timeout. | Too small → boot fails on a slow handshake; huge → slow boot when the server is down. |
| `retry-writes` | bool | `false` | Lets `Exec` follow the retry policy without a per-statement `Idempotent(true)`; CAS and batches are never retried regardless. | Off: `Exec` is not retried. On: duplicates are the configurer's responsibility. |
| `health` | bool | `true` | Whether this instance contributes a `health.Indicator` (name `cassandra:<name>`) for the actuator's readiness/startup probes. Set false to keep the instance out of the aggregated health report. | `health=false` → no `cassandra:<name>` component in `/readyz`. |

`timeout`, `connect-timeout` and `retry.*` come from the embedded `resilience.TimeoutRetry` and form this instance's static governance baseline; pushed rules win, and unset timeout/connect-timeout adopt the field-wise conservative floor of 3s / 1s. A positive `connect-timeout` is also mapped statically by `DefaultDriver` onto gocql's `ConnectTimeout` (gocql's dial does not read the governance round ctx). `retry.*` is the only source of retries (gocql's own RetryPolicy is left unset): once configured it applies only to calls that opt in — read terminals (`Iter`/`Scan`/`MapScan`) and `Exec` explicitly marked `Idempotent(true)` or covered by the instance's `retry-writes=true` — retrying transient CQL protocol errors (unavailable, overloaded, bootstrapping, read/write timeout, read/write failure) and transport errors; default `Exec` writes, CAS and batches are never retried (`resilience.NoRetry`; CAS and batches stay no-retry even with `retry-writes=true`), and client verdicts, CAS write unknown and `ErrNotFound` are not retried either.

### 3.2 Instrumentation

There are no observability config keys in this starter — instrumentation is always on.
No `otel.*` keys exist either (unlike starter-redigo): the emitted signals ride the OTel
globals directly; import starter-otel or spans/metrics are no-ops. Address-source keys are
in §3.1 (`service-name` / `discovery` / `scheme` / `proxy`), not here.

### 3.3 Metrics / log field reference (declared by Exec, emitted by the resilience layer)

- Metrics: `db.client.operation.duration` (histogram, seconds) and `db.client.attempt.duration`
  (histogram, seconds, one per downstream try), plus `db.client.active_requests` (UpDownCounter)
  — attributes `db.system=cassandra`, `db.operation`, `status` (declared by the guarded layer; the
  emitter appends `status` and the `resilience.client.calls` counter).
- Access log: tag `_app_cassandra_access` (`log.RegisterAppTag("cassandra","access")`),
  one record per Exec at the resilience layer's levels: error → Warn; success with the
  statement argument (truncated to 512 bytes) → Debug; plain success → Info.
- Span: name `exec`, with `db.system` / `db.operation` / `db.statement`
  attributes (statement truncated to 512 bytes).

---

## 4. Verification & fault drills

### 4.1 Health via actuator

```bash
curl -s :9370/readyz | jq .          # components include "cassandra:a"
docker stop cassandra-example        # indicator re-queries system.local → DOWN
curl -s :9370/readyz                 # 503
docker start cassandra-example
```

### 4.2 Observe the Exec path

```bash
grep _app_cassandra_access app.log | tail -1
# db.system=cassandra db.operation=exec db.statement="INSERT ..." status=ok duration_ms=...
curl -s :9370/metrics | grep db.client   # call/attempt histograms + active_requests
```

Then confirm the batch path: run a `NewBatch(...).Exec(ctx)` and see a line with
`db.operation=batch` and an empty `db.statement`. A paged scan (`Iter` with `PageSize` small
enough to cross pages) emits one access-log line, one span and one metric sample PER PAGE —
every page is a governed call (§2.3).

### 4.3 Fault / resilience drill (needs governance: a configured rules source)

Configure a breaker or limiter for service `cassandra:127.0.0.1` under `spring.governance.*`, hammer
`Exec` inserts, and watch rejections surface as fast errors WITHOUT the statement executing
(no Cassandra-side rows), plus outcome counters from the resilience emitter. Flip the policy
at runtime — the executor hot-reloads without restart. Note the service label uses
`service-name` when set, otherwise `hosts[0]`: instance `b` with the same first host shares
instance `a`'s breaker bucket, and discovery-routed entries share the service name.

### 4.4 Fail-fast probe drill (`ping=true`)

```bash
docker stop cassandra-example && go run .   # with the instance's ping=true
# boot aborts: "failed to reach cassandra cluster 127.0.0.1" — the process
# never reaches serving. Restart the container and the same config boots clean.
# gocql also connects in CreateSession, so ping=false still fails or blocks at
# boot; the difference is the explicit HealthCheck bounded by ping-timeout.
```

---

## 5. Troubleshooting

| Symptom | Likely cause | Fix |
|---------|--------------|-----|
| Boot fails "failed to reach cassandra cluster" | Unreachable hosts / wrong credentials / TLS mismatch | gocql connects in `CreateSession`; the `ping` probe runs only when `ping=true` (default off, §2.2). Fix connectivity or auth; wait for full CQL readiness (Cassandra 5 boots slowly — check.sh allows 240s). |
| Boot fails "username and password must be set together" | Only one of the pair configured | Set both or neither [config.go]. |
| Bind validation rejects `consistency` | Typo in `consistency`; the binding expr checks the exact-match enum first | Use one of the nine listed values [config.go:130]; startup never reaches the driver's `unknown consistency` branch. |
| No spans/metrics from Exec | starter-otel not imported | The emitted signals ride the OTel globals; import starter-otel (access log still emits). |
| No access-log lines at all | The logger's level filter drops Debug/Info, or the `_app_cassandra_access` tag is filtered | Check the logger's level and its tag filter for `_app_cassandra_access`. |
| Breaker/limiter never triggers | The call went through a `*gocql.Session` obtained elsewhere, which bypasses the wrapper (the wrapper's driver statement is private) | Start statements and batches from `Client.Query`/`Client.Bind`/`Client.Exec`/`Client.NewBatch` (§2.3). |
| Two instances share one breaker unexpectedly | Service label is `cassandra:<hosts[0]>` (or `cassandra:<service-name>`) [client.go] | By design (multi-seed configs collapse to the first host; discovery-routed entries share the service name); split contact lists or use distinct service names if isolation is needed. |
| Health DOWN though Exec works | Probe scans system.local with the indicator ctx; check permissions/timeout | Inspect the component error body in /readiness. |

## 6. Design Health

| Metric | Value |
|--------|-------|
| Config keys | 21 top-level keys (including the `tls` group of 6 and the `retry.*` group of 6) |
| Required | 0 fixed — at least one of `hosts` / `service-name` |
| Quickstart external deps | 1 (Cassandra) |
| "Watch out" entries | 4 |

Design suspects (audit ledger — kept from the previous audit, still true):

- ~~Only `Exec` is guarded/observed~~ Fixed: the guarded `*Query` and `*Batch` wrappers cover
  the normal statement and batch paths (§2.3), and `Iter` pages through governed calls — every
  page is its own limiter/breaker/retry/timeout/observe unit.
- Service label uses `service-name` when set, else `hosts[0]`: multi-seed configs share one
  resilience bucket keyed on the first host, discovery-routed entries on the service name.
- Health indicator is per instance (`health=false` opts out); the startup probe is opt-in
  (`ping=true`) — the `health`/`ping` pair replaces redigo's `health.enabled`/`startup-ping`.
