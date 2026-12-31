# starter-tdengine Usage — Reference

Detailed usage reference. Overview: [README.md](README.md). All behavior claims are verified
against the starter source (`starter.go`, `config.go`, `client.go`, `driver.go`,
`tdengine_test.go`) and the runnable [examples/basic/](examples/basic/) — file:line
spot-checks in brackets below. **TDengine SQL semantics, the DSN format, and the driver-go
WebSocket connector are [TDengine's own documentation](https://docs.taosdata.com/reference/connector/go/)
(the WebSocket endpoint is served by
[taosAdapter](https://docs.taosdata.com/reference/taosadapter/))** — everything below is
go-spring's increment.

**Activation**: any `spring.tdengine` key (the module is `OnProperty("spring.tdengine")`, a
prefix check [starter.go:40]). The prefix names the implementation, so `conf.BindEach`
binds every `spring.tdengine.<name>` entry directly — no `backend` discriminator. Each
entry creates one `*StarterTDengine.Client` bean named `<name>`, plus a health indicator
named `tdengine:<name>`.

---

## 1. Complete worked project

One service with two TDengine clients against the same instance, plus probes, metrics and
tracing. File tree:

```
demo/
├── go.mod
├── main.go
├── service.go
└── conf/
    └── app.properties
```

**go.mod** (deps that matter):

```
require (
    github.com/taosdata/driver-go/v3 latest      // pulled in by the starter
    go-spring.org/spring           v1.3.x
    go-spring.org/starter-tdengine latest
    go-spring.org/starter-actuator latest        // optional: readiness + /metrics
    go-spring.org/starter-otel     latest        // optional: real trace/metric export
)
```

**main.go**:

```go
package main

import (
    "go-spring.org/spring/gs"
    _ "go-spring.org/starter-actuator"
    _ "go-spring.org/starter-otel"
    _ "go-spring.org/starter-tdengine"
    _ "demo/service"
)

func main() { gs.Run() }
```

**service.go** — inject the wrapper, run real SQL through the super-table idiom:

```go
package service

import (
    "context"

    "go-spring.org/spring/gs"
    "go-spring.org/starter-tdengine"
)

type Service struct {
    // Always the wrapper type *StarterTDengine.Client. It embeds the raw
    // *sql.DB, so the whole database/sql surface —
    // ExecContext/QueryContext/QueryRowContext/PingContext and the rest — is
    // promoted unchanged [client.go].
    Admin *StarterTDengine.Client `autowire:"a"` // no default database
    Power *StarterTDengine.Client `autowire:"b"` // DSN pins /power
}

func init() {
    gs.Provide(func(s *Service) gs.Runner {
        return func(ctx context.Context) {
            for _, q := range []string{
                "CREATE DATABASE IF NOT EXISTS power",
                "CREATE STABLE IF NOT EXISTS power.meters (ts TIMESTAMP, current FLOAT) TAGS (location BINARY(24))",
                "INSERT INTO power.d001 USING power.meters TAGS('beijing') VALUES (NOW, 10.5)",
            } {
                if _, err := s.Admin.ExecContext(ctx, q); err != nil {
                    panic(q + ": " + err.Error())
                }
            }
            var n int
            // Uses the "b" client whose DSN already selects the power database.
            if err := s.Power.QueryRowContext(ctx, "SELECT COUNT(*) FROM meters").Scan(&n); err != nil {
                panic(err)
            }
        }
    })
}
```

**conf/app.properties** — the complete surface actually used above (DSN values copied from
[examples/basic/conf/app.properties](examples/basic/conf/app.properties)):

```properties
# --- two clients, one instance ------------------------------------------------
# DSN format is the driver's unified form; ws() = WebSocket via taosAdapter:6041.
spring.tdengine.a.dsn=root:taosdata@ws(127.0.0.1:6041)/
spring.tdengine.a.pool.max-active=4
spring.tdengine.a.pool.max-idle=2

spring.tdengine.b.dsn=root:taosdata@ws(127.0.0.1:6041)/power

# --- observability is always on: the resilience layer emits the spans and -----
# db.client.* metrics on starter-otel's globals, and the access log rides the
# log package's levels. The starter only declares each statement's identity.

# --- actuator + otel ---------------------------------------------------------
spring.actuator.addr=:9370
spring.observability.service-name=demo
spring.observability.trace.exporter=otlp-grpc
spring.observability.trace.endpoint=127.0.0.1:4317
spring.observability.metrics.exporter=prometheus
```

**Verify** (start TDengine first — the [examples/basic/'s docker-compose.yml](examples/basic/docker-compose.yml)
ships 3.3.6.0 with taosAdapter on 6041):

```bash
docker compose -p gs-tdengine-demo up -d          # wait ~30s; taosAdapter boots late
go run .                        # boot fails fast if the DSN is unreachable (needs ping=true; off by default, §2.1)
curl -s :9370/readyz | jq .     # components include tdengine:a and tdengine:b
curl -s :9370/metrics | grep -E 'db_client_(operation|attempt)_duration'   # per-statement histograms
grep _app_tdengine_access app.log | tail -3        # one record per statement
docker exec -it <container> taos -s "SELECT COUNT(*) FROM power.meters"   # 1
```

The [examples/basic/](examples/basic/) itself (single client `a`, self-asserting round trip via
`check.sh`) is the smoke-verified anchor; the otel/actuator block above is the standard
combo from the client family.

---

## 2. Assembly & timing

### 2.1 Bean lifecycle

```
import starter-tdengine
  └─ gs.Module(OnProperty("spring.tdengine")) fires when any spring.tdengine key exists
        └─ conf.BindEach(p, "${spring.tdengine}", ...)
              → one Config per <name> entry
              ├─ Provide(newClient, IndexArg(1, ValueArg(c)),
              │         IndexArg(2, TagArg(c.Driver))).Name(<name>)
              │       .Destroy((*Client).Close).Caller(1)
              └─ Provide health.Indicator named "tdengine:<name>", exported as
                  health.Indicator (registered unless the instance sets health=false)

gs.Run()
  ├─ ctor newClient [starter.go]: the injected Driver bean — required, never nil; the
  │     bundled DefaultDriver is registered unconditionally and the entry selects
  │     its Driver by name: spring.tdengine.<name>.driver = <bean-name> (empty =
  │     the single Driver bean in the container, fine only while the bundled
  │     DefaultDriver is the only one; an application Driver must be named and
  │     selected explicitly, else boot fails as ambiguous; naming a missing bean
  │     fails startup)
  │     → d.CreateClient(ctx, name, c, center): the ctor hands the driver the injected
  │       *outbound.Runtime (variable center); the *resilience.Manager / *clientfault.Manager
  │       it needs are read from the center (via center.ResilienceClient() / center.FaultClient()) →
  │       ParseDSN → taosws.NewConnector → NewClient
  │     → NewClient [client.go]: builds the slot, wraps the connector
  │       (guardedConnector), opens the *sql.DB pool, translates the pool block
  │       onto it, registers the pool's stats snapshot with the runtime's pool
  │       observer — identity + guard installed in one act, no Init hook
  │     → NewClient computes serviceLabel ("tdengine:<dsn addr>") and
  │       exec = center.ExecutorFor("tdengine", serviceLabel), then installs it on the
  │       slot — the client is complete when it is returned. The resilience manager
  │       is required — the container always supplies it; there is no
  │       unmanaged/observe-only fallback
  │     → ping=true only: fail-fast probe HealthCheck(ctx, cl) — a PingContext bounded
  │       by 10s, run AFTER assembly; on error the half-built client is Destroyed and
  │       the boot fails
  ├─ readiness: indicator runs HealthCheck (a db.PingContext) per instance
  └─ SIGTERM → PreStop (pool observer): unregister pool metrics; Close: exec.Close → db.Close
```

A wrong DSN, wrong credentials, or a server older than the driver's minimum fails the boot —
the process never reaches "serving" with a dead TDengine (version floor: driver-go v3.8.2
needs server ≥ 3.3.6.0 on the WebSocket path; see the README's design notes).

**Assembly extension point**: client assembly is owned by a `Driver` (interface,
`driver.go`). The bundled `DefaultDriver` is registered **unconditionally**
(`gs.Provide(func() Driver {...})`); nothing overrides or displaces it. A company/umbrella
starter provides its own `Driver` bean as a **named** bean (a
`gs.Provide(func() StarterTDengine.Driver{...}).Name("corp")`, so it can inject config bound
from the properties file at wiring time) that coexists with the bundled one. Every entry
under `spring.tdengine` is built through the bean its `${driver}` key names; an empty key
means the single `Driver` bean in the container, which holds only while the bundled
`DefaultDriver` is the only one — once the application registers its own, an empty key is a
startup error, so name the bean and set `spring.tdengine.default-driver` once, or `driver`
on the instances that should be built through it. The constructor requires a Driver — there
is no nil fallback inside assembly.
The module registers its implementation; the config selects which one is used.

### 2.2 The statement seam — exact order and why

`database/sql` offers no interceptor chain, so the guard lives at the `driver.Conn` level:
DefaultDriver wraps the taosWS connector in `guardedConnector`, and every pooled connection
is a `guardedConn` [driver.go:96-124]. This is the database/sql analog of the gorm callback
chain and the HTTP RoundTripper adapters — and it means protection is **per-statement and
transparent**: no opt-in at call sites, ORMs layered on the pool are covered too
[driver.go:115-124; see the README's design notes].

One statement, e.g. `QueryContext("SELECT COUNT(*) ...")`:

```
*sql.DB pool
  └─ guardedConn.QueryContext [driver.go]
        ├─ declare: chain.WithOperation(ctx, operation("query", sql)) — the
        │    statement's identity goes on ctx BEFORE the executor runs, because the
        │    executor reads it at Execute entry: a declaration made inside it (per
        │    attempt) would be read by nobody [driver.go].
        ├─ run: resilience.Run(ctx, exec, chain.Call{}, call)
        │    (OUTER: rate limit / breaker / fault decide BEFORE the statement runs; a
        │     rejection never reaches the connection — unit-tested [tdengine_test.go:62-76].
        │     The resilience manager is required — the container always supplies it, so
        │     the declaration always reaches the governed emitter.)
        │    └─ the resilience executor EMITS (the starter emits nothing itself): one
        │         call span ("query"), the call-level db.client.operation.duration and
        │         one db.client.attempt.duration per downstream attempt, the
        │         resilience.client.calls counter, and one access log — retries included.
        └─ taosWS conn → websocket → taosAdapter
```

Contrast with starter-redigo, where the declaration rides an interceptor above the
breaker: here the declaration is made at the call seam and the executor is outermost, so
the emitter sees the whole call. driver-go ships no instrumentation of its own, so this
starter only declares the statement's identity (see driver.go); the resilience layer is
the single emitter of all three signals (span + metrics + log).

The prepared-statement path is guarded too: `PrepareContext` is a round of its own
(declared `prepare` — the driver initializes a server-side statement handle and sends it
the SQL), and the statement it returns is a `guardedStmt` whose every `Exec`/`Query` runs
through the chain, declared on the SQL it was prepared with. One limit: `driver.Stmt`
carries no context, so a timeout on that round does not reach the wire — the driver's own
`readTimeout` bounds the exchange; limiter, breaker, fault layer and every signal still
apply.

**Blame rule**: an error carrying a server code (`*taoserrors.TaosError` whose code is
neither the driver's UNKNOWN nor invalid-connection) is marked `chain.AnswerError` before
the round settles — the server answered the statement, so it is no endpoint-failure
evidence (no failure streak, no breaker evidence), exactly as the redis family treats a
server-side reply error. No retry class is declared (the driver publishes no code table).

What is NOT covered by the guard:

- The dial (`guardedConnector.Connect`): it sits outside every statement's round, and
  taosWS ignores the context it is handed — so `connect-timeout` does not bound it. It is
  counted (dialed / dialFailed) for the pool metrics.
- `Begin` delegates: TDengine has no transactions; the underlying driver reports that.
- The health probe (`PingContext`) does not pass through the declaration/executor.
- Result-set reading after `QueryContext` returns: `rows.Next()` runs outside the round.

A slot whose executor is nil passes statements through untouched — the zero-config
pass-through, unit-tested at the slot level [tdengine_test.go:51-58]. Through the
constructor the slot always gets an executor ([NewClient] installs one), and the
resilience manager is required — the container always supplies it, so in practice a
statement is always observed and governed.

### 2.3 Service label

`serviceLabel` takes the display-safe address of the DSN's first endpoint
("root:taosdata@ws(127.0.0.1:6041)/power" → "127.0.0.1:6041") and builds
`tdengine:<addr>` [starter.go `dsnAddr`, client.go]. The address is read through the
driver's own parser and normalizer (taosws.ParseDSN + Normalize) — the DSN has one reader,
the starter keeps no grammar of its own. Limiter/breaker state is scoped per TDengine
instance, not per statement or per database: two clients to the same host:port (instances
`a` and `b` above) share one bucket even though their DSNs differ; a multi-endpoint DSN
(`ws(a,b)`) is one client and therefore one bucket, named by its first endpoint.

---

## 3. Per-key behavior reference

All keys live under `spring.tdengine.<name>.` — the prefix names the implementation; every
entry is an instance, bound per instance via `conf.BindEach` (not the absolute-property
starter-Pool rule). Complete list, verified against `grep -rhoE 'value:"[^"]+"'`:

| Key | Type | Default | Behavior / interactions | Misconfiguration consequence |
|-----|------|---------|-------------------------|------------------------------|
| `driver` | string | `` | Names the `Driver` bean that assembles the client. Empty inherits `spring.tdengine.default-driver`; when that is empty too, the single `Driver` bean in the container — fine while the bundled `DefaultDriver` is the only one; once the application registers its own `Driver`, an empty key is an ambiguity error, so name the bean to use. | Typo → boot error. |
| `spring.tdengine.default-driver` | string | `` | Family-level key beside the entries (an instance cannot be named `default-driver`): the Driver bean every entry with an empty `driver` is built through. Set it once in the organization's baseline instead of on every entry; an entry's own `driver` overrides. | Typo → the first entry that inherits it fails at boot. A map under this key → boot error. |
| `dsn` | string | — | **required** (expr `$ != ''` [config.go:41]). Driver's unified DSN `[user[:password]@]ws(host:port)/[dbname][?params]`. Also the source of the resilience service label (§2.3) and of boot error messages. TLS is expressed here as the `wss(...)` scheme plus the DSN parameter `skipVerify=true`; the driver (`ws/unified/dsn.go`) has no certificate parameters, so there is no `tls.*` block. | Empty → boot error at bind. Wrong addr/credentials → error on first use (or the fail-fast ping error "failed to reach tdengine at <addr>" when `ping=true`). |
| `pool.max-active` | int | 10 | `db.SetMaxOpenConns` on the embedded pool (0 = unlimited). The shared `connpool.Settings` block, translated onto database/sql. | Too low → statements queue waiting for a free conn. |
| `pool.max-idle` | int | 5 | `db.SetMaxIdleConns`. ⚠ Should be ≤ max-active (database/sql silently caps it, but a value above is a config smell). | Larger than open conns → clamped, idle churn. |
| `pool.max-lifetime` | duration | 2m | `db.SetConnMaxLifetime`: a connection's total age. The family's default; there is no discovery to follow here, so a longer value is safe. | — |
| `ping` | bool | `false` | Startup connectivity probe: when true the ctor pings once (`HealthCheck`) and fails the boot if unreachable, restoring fail-fast. Off by default so a server that is not up yet does not block startup. | `ping=true` against a down server → boot error "failed to reach tdengine at <addr>". |
| `ping-timeout` | duration | `1500ms` | Budget of the `ping` startup probe: one dial, TLS handshake, auth and a trivial request. Raise it only for a genuinely slow handshake; a server that is not up yet is a reason to leave `ping` off. | Too small → boot fails on a slow handshake; huge → slow boot when the server is down. |
| `health` | bool | `true` | Whether this instance contributes a `health.Indicator` (name `tdengine:<name>`) for the actuator's readiness/startup probes. Set false to keep the instance out of the aggregated health report. | `health=false` → no `tdengine:<name>` component in `/readyz`. |

Client assembly is owned by the `Driver` bean (see §2.1): the bundled `DefaultDriver`,
registered unconditionally, or an application-provided bean — each entry selects one by
name via `driver`. No observability keys exist —
instrumentation and pool metrics are always on (§4.2). Pool metrics follow the family's
`connpool.*` vocabulary with the `pool` attribute set to the service label; `database/sql`
keeps no reuse counter, so the `hit` outcome of `connpool.acquire.total` is never reported
for this starter (reuse reads as the idle/active water levels), while `dialed` and `failed`
are counted at the connector.

---

## 4. Verification & fault drills

### 4.1 Health via actuator

```bash
curl -s :9370/readyz | jq .      # components: tdengine:a, tdengine:b (probe = PingContext)
docker stop <tdengine>           # indicator's ping fails → component flips DOWN
curl -s :9370/readyz             # 503 OUT_OF_SERVICE
docker start <tdengine>
```

The probe draws a real websocket connection and exercises taosAdapter's action chain
[`HealthCheck`] in `starter.go`.

### 4.2 What the starter declares, and what the resilience layer emits

The starter emits nothing per call: it declares each statement's identity on the context
(`driver.go`) — the statement kind (`exec`/`query`), the `db.system`/`db.operation` labels,
and the SQL as `db.statement` detail (truncated to 512 bytes). The resilience layer, the one
point on the executor chain that sees a whole call, emits every signal from that declaration.

| Signal | Name / shape | Attributes |
|--------|--------------|------------|
| Span | `exec` / `query` (operation name; the resilience layer opens it) | `db.system=tdengine`, `db.operation=exec\|query`, `db.statement=<sql, truncated to 512 bytes>` |
| Metric | `db.client.operation.duration` (histogram, s) — per call, retries included | `db.system`, `db.operation`, `status` |
| Metric | `db.client.attempt.duration` (histogram, s) — per downstream attempt | `db.system`, `db.operation`, `status` |
| Metric | `db.client.active_requests` (up-down counter) | `db.system`, `db.operation` |
| Metric | `resilience.client.calls` (counter) | `system=tdengine`, `service`, `status=ok\|error`, plus a total `resilience.error_type` (a gate word or `call_timeout`, `connect_failed`, `resource_exhausted`, `context_canceled`, or `unknown`) |
| Log | tag `_app_tdengine_access` | db.system=tdengine db.operation=… status duration_ms; error → Warn, success with the SQL → Debug, plain success → Info |

Without starter-otel, spans/metrics are no-ops (global providers empty) — only the access
log emits, and it carries no trace_id.

```bash
curl -s :9370/metrics | grep -E 'db_client_(operation|attempt)_duration|db_client_active'
grep _app_tdengine_access app.log | tail -1
# db.system=tdengine db.operation=exec status=ok duration_ms=... "INSERT INTO power.d001 ..."
```

### 4.3 Resilience drill

With a configured governance rules source, define a policy for service `tdengine:127.0.0.1:6041`
(§2.3) — e.g. a rate limit. Hammer `ExecContext`; over-limit statements are rejected with
`resilience.ErrRateLimited` **without reaching the connection** (unit-tested
[tdengine_test.go:62-76]), surface in `resilience.client.calls{resilience.error_type="rate_limited"}` and in a
Warn line under the `_app_tdengine_access` tag. Flip the policy at runtime — the executor
hot-reloads via the governance center without restart.

### 4.4 Fail-fast drill

```bash
docker stop <tdengine> && go run .    # exits with "failed to reach tdengine at 127.0.0.1:6041"
```

The startup ping runs only when `ping=true` and is bounded by 10s [starter.go:98-108] — a
boot that succeeds proves credentials, DSN and server version are all good; with the default
`ping=false` the failure surfaces on first use instead of at boot.

---

## 5. Troubleshooting

| Symptom | Likely cause | Fix |
|---------|--------------|-----|
| Boot fails "failed to reach tdengine at ..." | Unreachable addr / wrong credentials / taosAdapter not up yet | Fix DSN; wait for port 6041 (the image boots several services — check.sh waits 90s + 5s). |
| Boot fails, driver version error | Server < 3.3.6.0 on the WebSocket path (driver-go v3.8.2 floor) | Upgrade the server image. |
| Boot fails at bind on `dsn` | Empty or missing `spring.tdengine.<name>.dsn` | The expr tag enforces non-empty — set it. |
| Health DOWN though SQL works | Probe draws a fresh conn while the pool is exhausted (pool.max-active too low) | Raise pool.max-active; inspect the component error body in /readiness. |
| No spans/metrics | starter-otel not imported | The resilience layer emits on the OTel globals; import starter-otel. |
| No access log lines | Logger level drops Debug/Info, or the log tag is filtered | Check the logger level and logger config for `_app_tdengine_access`. |
| A prepared statement's timeout does not fire on the wire | `driver.Stmt` carries no context; the round's deadline cannot reach the driver | Bound the exchange with the driver's `readTimeout` DSN param; the breaker still sees the failure. |
| A server error ("table does not exist") does not trip the breaker | By design: a server-coded reply is an answer, not endpoint evidence | Fix the statement; a real outage (transport failure) still trips it. |
| `connpool.acquire.total{outcome="hit"}` missing | `database/sql` exposes no reuse counter | Read reuse from the idle/active water levels. |
| Breaker state shared across "databases" | Service label is per host:port, DSN params ignored | Intentional (per-instance scoping); split backends by host to get separate buckets. |
| `Begin` errors | TDengine has no transactions | By design — the driver reports it. |

## 6. Design Health

| Metric | Value |
|--------|-------|
| Config keys | 8 instance keys (`pool.*` counted as one block) |
| Required | 1 (`dsn`) |
| Quickstart external deps | 1 (TDengine + its bundled taosAdapter) |
| "Watch out" entries | 4 |

Design suspects (kept from the previous audit, plus new):
- DSN is an opaque string — two DSNs differing only in params or database share one
  bucket, and a multi-endpoint DSN is one bucket named by its first endpoint.
- No `tls.*` block and no `service-name`, unlike sibling starters — both driver limits, not
  omissions: taosWS exposes no certificate hooks (TLS is the DSN's `wss://` + `skipVerify`)
  and owns failover between the DSN's endpoints itself.
- `driver.Stmt` carries no context: a prepared statement's round cannot time out on the wire.
- The health indicator is per instance (`health=false` opts out); the startup probe is
  opt-in (`ping=true`) — the two knobs redigo splits into `health.enabled`/`startup-ping`.
