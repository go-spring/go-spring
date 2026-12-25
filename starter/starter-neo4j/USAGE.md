# starter-neo4j Usage — Reference

Detailed usage reference. Overview: [README.md](README.md). All behavior claims are verified
against the starter source (`starter.go`, `config.go`, `client.go`, `run.go`, `result.go`, `driver.go`,
`health.go`) and the runnable examples ([examples/load/wiring_test.go/](examples/load/wiring_test.go/), [example-otel/](example-otel/),
[example-cloudnative/](example-cloudnative/), [examples/load/source.go/](examples/load/source.go/)) — file:line
spot-checks in brackets below. **Cypher semantics and the neo4j-go-driver API are
[the driver's own documentation](https://neo4j.com/docs/go-manual/current/)** — everything below
is go-spring's increment.

**Activation**: any `spring.neo4j.*` key (the module is `OnProperty("spring.neo4j")`, a prefix
check). The `spring.neo4j` prefix names the implementation, so every `spring.neo4j.<name>`
entry is an instance and creates one `*StarterNeo4j.Client` bean named `<name>`, plus a
health indicator named `neo4j:<name>`. There is no `backend` discriminator.

---

## 1. Complete worked project

Two instances (direct + pool-tuned), probes, metrics/tracing, and the governance guard. File tree:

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
    github.com/neo4j/neo4j-go-driver/v5 v5.28.4
    go-spring.org/spring               v1.3.x
    go-spring.org/starter-neo4j        latest
    go-spring.org/starter-actuator     latest   // optional: readiness + /metrics
    go-spring.org/starter-otel         latest   // optional: real trace/metric export
)
```

**main.go**:

```go
package main

import (
    "go-spring.org/spring/gs"
    _ "go-spring.org/starter-actuator"
    _ "go-spring.org/starter-neo4j"
    _ "go-spring.org/starter-otel"
    _ "demo/service"
)

func main() { gs.Run() }
```

**service.go** — inject the wrapper and run real Cypher through the instrumented seam:

```go
package service

import (
    "context"

    "github.com/neo4j/neo4j-go-driver/v5/neo4j"
    "go-spring.org/spring/gs"
    "go-spring.org/starter-neo4j"
)

type Service struct {
    // Always the wrapper type *StarterNeo4j.Client. Nothing is embedded: the
    // raw driver is reachable only through Raw(), and every method on the
    // wrapper and on the Session/Transaction/Result it hands out is governed.
    Graph     *StarterNeo4j.Client `autowire:"graph"`
    Analytics *StarterNeo4j.Client `autowire:"analytics"`
}

func init() {
    gs.Provide(func(s *Service) gs.Runner {
        return func(ctx context.Context) {
            // Write + read through ExecuteQuery: the instrumented counterpart
            // of neo4j.ExecuteQuery, taking the starter's *Client. It is ONE
            // governed call (span + metrics + access log + guard).
            _, err := StarterNeo4j.ExecuteQuery(ctx, s.Graph,
                "MERGE (p:Person {name: $name}) SET p.age = $age RETURN p",
                map[string]any{"name": "alice", "age": 30},
                neo4j.EagerResultTransformer)
            if err != nil {
                panic(err)
            }
            // Typed single-value result via a transformer.
            n, err := StarterNeo4j.ExecuteQuery[int](ctx, s.Graph,
                "MATCH (p:Person) RETURN count(p)",
                nil, neo4j.SingleResultTransformer[int]())
            _ = n // 1
            _ = err

            // Manual session code is governed too: NewSession hands back the
            // wrapper's own Session, and each call on it (and on the
            // Transaction/Result it returns) places its driver call in the
            // chain. Close is a plain forward.
            sess := s.Analytics.NewSession(ctx, neo4j.SessionConfig{})
            defer sess.Close(ctx)
            _, err = sess.ExecuteWrite(ctx, func(tx *StarterNeo4j.Transaction) (any, error) {
                res, err := tx.Run(ctx, "MATCH (p:Person) RETURN p.name", nil)
                if err != nil {
                    return nil, err
                }
                _, err = res.Consume(ctx)
                return nil, err
            })
            _ = err
        }
    })
}
```

**conf/app.properties** — the complete surface actually used above:

```properties
# --- instance "graph": direct address, defaults elsewhere -------------------
spring.neo4j.graph.uri=bolt://127.0.0.1:7687
spring.neo4j.graph.username=neo4j
spring.neo4j.graph.password=password

# --- instance "analytics": tuned pool, own health indicator -----------------
spring.neo4j.analytics.uri=bolt://127.0.0.1:7687
spring.neo4j.analytics.username=neo4j
spring.neo4j.analytics.password=password
spring.neo4j.analytics.max-connection-pool-size=50
spring.neo4j.analytics.connection-acquisition-timeout=30s

# --- observability (starter-otel: OTLP exporter + prometheus) ---------------
spring.observability.service-name=demo
spring.observability.trace.exporter=otlp-grpc
spring.observability.trace.endpoint=127.0.0.1:4317
spring.observability.trace.insecure=true
spring.observability.metrics.exporter=prometheus

# --- actuator: readiness folds in neo4j:graph and neo4j:analytics -----------
spring.actuator.addr=:9370
# --- governance: guard for every call on the wrapper ---------------------------
# NOTE: governance RULES go in conf/governance.properties, wired by the examples/load/wiring_test.go's source starter (source.go) (see cloud/governance/controlplane/source's USAGE).
spring.resilience.driver=default
spring.governance.client.resilience.rate-limit=100
spring.governance.client.resilience.max-retries=1
spring.governance.client.resilience.timeout=500ms
```

**Verify** (start Neo4j first — `docker run -d -e NEO4J_AUTH=neo4j/password -p 7687:7687 -p 7474:7474 neo4j:5`,
or use [examples/load/wiring_test.go/docker-compose.yml](examples/load/wiring_test.go/docker-compose.yml)):

```bash
go run .                          # boot fails fast if Neo4j is unreachable (needs ping=true; off by default)
curl -s :9370/readyz | jq .       # components include "neo4j:graph", "neo4j:analytics"
curl -s :9370/metrics | grep -E 'db.client.operation'   # per-query duration histogram
grep _app_neo4j_access app.log | tail -3   # one access record per governed call
cypher-shell -a bolt://127.0.0.1:7687 -u neo4j -p password \
  'MATCH (p:Person {name:"alice"}) RETURN p.age'        # 30
```

---

## 2. Assembly & timing

### 2.1 Bean lifecycle

```
import starter-neo4j
  └─ gs.Module(OnProperty("spring.neo4j")) fires when any spring.neo4j.* key exists
        └─ conf.BindEach("${spring.neo4j}") → one Config per <name> entry
              (the prefix names the implementation; every entry is an instance)
              ├─ Provide(newClient).Name(<name>)
              │    .Destroy((*Client).Destroy).Caller(1)
              └─ Provide health.Indicator named "neo4j:<name>", exported
                 (injects the wrapper by name; probes the raw driver it holds)
                 [health.go]

gs.Run()
  ├─ ctor [newClient]: log instance creation
  │   ├─ the entry's own `${discovery}` label rides on `c.Discovery` (no family-wide
  │   │  fallback); the driver reads that label and, if service-name is set and mesh off,
  │   │  runs resolveSeed itself → one eligible endpoint becomes the routing seed, its address
  │   │  spliced into the URI host [driver.go]; the same resolver also feeds the driver's
  │   │  AddressResolver fallback, so a routing client can re-find the cluster after the seed
  │   │  host dies. No loadbalance authority is involved: the seed is not a per-call pick
  │   ├─ required Driver bean — the bundled DefaultDriver registered
  │   │  unconditionally; the entry selects one by name:
  │   │  spring.neo4j.<name>.driver = <bean-name>; empty means the single
  │   │  Driver bean in the container (fine only while the bundled
  │   │  DefaultDriver is the only one; an application Driver must be named
  │   │  and selected explicitly, else boot fails as ambiguous); naming a
  │   │  missing bean fails startup
  │   ├─ d.CreateClient(ctx, name, c, center) (auth + pool knobs + TLS) returns the *Client
  │   │  COMPLETE — identity (session + service label) and governance both applied
  │   │  [DefaultDriver.CreateClient]; center is the injected *outbound.Runtime,
  │   │  handing out the resilience/fault authorities (the resilience manager is required)
  │   ├─ [NewClient]: service = label.ServiceLabel("neo4j",
  │   │  ServiceName, URI) → center.ExecutorFor("neo4j", service) — the governed executor
  │   │  (fault over resilience over observe, see [outbound.Runtime.ExecutorFor]); the runtime is always
  │   │  present (the resilience manager is required)
  │   └─ ping=true only: fail-fast HealthCheck (VerifyConnectivity on the raw driver),
  │      bounded by ping-timeout; on failure the client is destroyed
  │      and the boot aborts
  ├─ readiness: indicator runs [HealthCheck] per probe
  └─ SIGTERM → [Client.Destroy]: exec.Close →
      driver.Close(context.Background())
```

There is no `Init` hook: the wrapper is complete when `newClient` returns — governance is applied
inside the constructor (`NewClient`), not patched on afterwards. A probe failure destroys an
already-governed client (`Destroy`) rather than leaking the executor.

**Assembly extension point**: client assembly is owned by a `Driver` (interface,
`driver.go`). A company/umbrella starter may provide its own `Driver` as a **named
container bean** (a `gs.Provide(func() StarterNeo4j.Driver{...}).Name("corp")`, so it can inject
config bound from the properties file at wiring time); every instance whose `driver` key names
it is then built through it. `CreateClient(ctx, name, c, center)` receives the injected
`*outbound.Runtime`; the driver resolves the discovery backend itself from
`center.Directory.Get(c.Discovery)` — the entry's own `${discovery}` label rides on the config
(there is no family-wide fallback), so no pre-resolved backend is passed. The starter registers
the bundled `DefaultDriver` unconditionally — nothing overrides or displaces it. Each instance
selects its Driver with `spring.neo4j.<name>.driver = <bean-name>`; empty means the single
`Driver` bean in the container, which holds only while the bundled `DefaultDriver` is the only
one. Once the application registers its own `Driver`, an empty key is a startup error (two
candidates): name the bean and set `spring.neo4j.default-driver` once, or `driver` on the
instances that should be built through it.
The module registers its implementation; the config selects which one is used.

An unreachable server, or bad TLS material fails the boot — the process never reaches "serving"
with a dead Neo4j.

Teardown is named `Destroy`, not `Close`: `Client` no longer implements
`neo4j.DriverWithContext` (nothing is embedded), so the gs lifecycle method is free to take
its plain name; `Destroy` releases the executor and closes the raw driver (client.go).

### 2.2 What governance covers — and how

neo4j-go-driver speaks the binary Bolt protocol, ships no official OpenTelemetry
instrumentation, and exposes no transport/dialer/hook to intercept a command — and its
`ExecuteQuery` is a package-level generic function, not a method on the driver. So the only
seam is in front of each method: the wrapper types are the governed surface, and `run.go` is
the one function they all share (the same shape as starter-mongodb).

| Type / entry | Governed calls (op) | Plain forwards |
|--------------|--------------------|----------------|
| `Client` | `VerifyConnectivity` (`verifyConnectivity`) | `NewSession` (sends nothing; hands back the wrapper's `Session`), `ExecuteQueryBookmarkManager`, `Target`, `Raw()` |
| `StarterNeo4j.ExecuteQuery[T]` | the whole query as ONE call (`executeQuery`) — the driver's `neo4j.ExecuteQuery` is a generic function, so this entry is too | — |
| `Session` | `Run` (`run`), `ExecuteRead` (`executeRead`), `ExecuteWrite` (`executeWrite`), `BeginTransaction` (`begin`) | `LastBookmarks`, `Close`, `Raw()` |
| `Transaction` (inside `ExecuteRead`/`ExecuteWrite`) | `Run` (`run`) | `Raw()` — commit/rollback are the driver's business for a managed transaction |
| `ExplicitTransaction` | `Run` (`run`), `Commit` (`commit`) | `Rollback`, `Close`, `Raw()` |
| `Result` | `Next`, `NextRecord`, `Peek`, `PeekRecord`, `Collect`, `Single`, `Consume`, `Records` (each a `pull`, carrying the statement's Cypher) | `Keys`, `Err`, `Record`, `IsOpen`, `Raw()` |

Nothing is embedded. The raw driver, session, transaction and result are reachable only
through the `Raw()` methods, and whatever goes through them is neither governed nor observed —
including `neo4j.ExecuteQuery(ctx, c.Raw(), ...)`, which opens a raw session.

**Retry ownership** is the one rule worth knowing (`opKind`, run.go):

- An **auto-commit** statement (`Session.Run`) and `VerifyConnectivity`
  follow the configured retry policy — the governance layer may re-run the whole call.
- A call **inside a transaction** is never re-run by the governance layer
  (`resilience.NoRetry`): the managed transactions (`ExecuteRead`/`ExecuteWrite`/`ExecuteQuery`)
  and every message of an explicit transaction (`begin`, `run`, `commit` — a second COMMIT would
  be issued on a transaction that is already over). Timeout, breaker and limiter still apply
  to them. The driver's own transaction retry is pinned to zero (`MaxTransactionRetryTime`),
  so a transient failure inside a transaction surfaces to the caller on the first run.
- A **result fetch** (`pull`) is never re-run either, whatever the statement's kind: the
  driver's result keeps its first error, so a retry round would only read it again.
- Outcome classification (shared by every call): a `ClientError` is the server's definite
  verdict on the request — returned verbatim, counted against neither the breaker nor the
  retry schedule; a `TransientError` is retry-eligible where the policy applies at all.

| Also automatic | What it is |
|----------------|------------|
| health indicator `neo4j:<name>` | `HealthCheck` (a `VerifyConnectivity` on the **raw** driver, so readiness reflects the backend rather than the rate limiter) per actuator probe, unless the instance sets `health=false` |
| observe layer applied by the runtime's executor (`observe.WrapClientExecutor`) | the single emitter: span + `db.client.*` metrics + access log, read off the declared operation |

The starter only declares the operation ([run.go]) and the resilience layer emits it —
`NewClient` builds the client's executor from the governance runtime (`Runtime.ExecutorFor`,
which wraps with `observe.WrapClientExecutor`), so the emitter is the one point on the
chain that sees a whole call, retries included. The signals are no-ops on the OTel globals
starter-otel installs, while the access log always emits at the log package's native levels.

Emissions per governed call:

- span: name = `op` (e.g. `"run"`, `"pull"`, `"executeQuery"`), attributes `db.system=neo4j`,
  `db.operation=<op>`, `db.statement=<Cypher, truncated at 512 bytes>` where the call has one
  (a transaction callback, `begin` and `commit` carry none); the span is opened by the
  resilience emitter (kind internal) so it covers every attempt
- metrics: the call-level `db.client.operation.duration` histogram, the attempt-level
  `db.client.attempt.duration` histogram, and `db.client.active_requests` (in-flight gauge),
  all labeled with db.system/operation
- access log: one record per call under log tag `_app_neo4j_access` (`log.RegisterAppTag`)
  at native levels — error → Warn; success with the captured Cypher argument → Debug;
  plain success → Info

### 2.3 One query through the actual layers: `ExecuteQuery(... "MATCH ...")`

1. `ExecuteQuery` builds the operation's identity (`operation("executeQuery", query)`,
   [run.go]) and passes it **explicitly** to the executor — no span, gauge or log is touched
   here.
2. It then runs the call through `chain.Run(ctx, client.exec, op, fn)` [run.go]. `client.exec`
   is fixed at construction, so the call routes through the client's executor — rate limit /
   breaker / timeout scoped to the service label `neo4j:<service-name|uri>` [client.go], and,
   because the executor was wrapped by `observe.WrapClientExecutor`, the emitter reports
   the operation passed to it. Retry is narrowed away for this call (it is
   a transaction call, §2.2).
3. The emitter opens the call span, then `neo4j.ExecuteQuery[T]` runs the Cypher on the raw
   driver (driver-side transaction retry is pinned to zero; see the
   [driver manual](https://neo4j.com/docs/go-manual/current/) for the semantics it would have).
4. The emitter records the call-level and attempt-level duration histograms, balances the
   gauge, ends the span, and emits the access-log record with the outcome.

The same walk holds for `Session.Run` (op `run`, retry per policy) and for every `Result`
fetch (op `pull`). Only calls made through `Raw()` bypass declaration and emission.

### 2.4 Discovery addressing — seed plus routing-mode recovery

When `service-name` is set and mesh mode is off, the driver resolves the backend the entry's
`discovery` label names from `center.Directory.Get(c.Discovery)`, builds a Resolver on it, and
`resolveSeed` picks one eligible endpoint (non-disabled; healthy and non-draining preferred; a
direct address on failure) whose address is spliced into the URI host [driver.go]. That is a
**routing seed**, not load balancing: the driver builds its pool over it and owns every later
server choice. What keeps following the naming service is the driver's own `AddressResolver`
hook, installed over the same resolver [driver.go]: the routing driver consults it after both its
last-known routers and the seeded root router failed, i.e. exactly when the seeded host
disappeared. So a routing-mode client recovers onto the current cluster without a restart. On a
registry hiccup the hook hands back the address the driver already had, so it never turns a bad
read into an empty router list. In mesh mode (`GS_MESH_MODE=on`) the sidecar owns discovery+LB
and the URI is used unchanged [starter.go].

`service-name` requires a routing scheme (`neo4j`, `neo4j+s`, `neo4j+ssc`). Pairing it with a
direct scheme (`bolt`, `bolt+s`, `bolt+ssc`) is rejected by `Config.Validate` at bind time: a
direct driver builds one pool over one address and never consults discovery again, so the seed
would be pinned forever. Direct addressing (VIP/sidecar/single instance) stays valid — it simply
carries its address in the URI and leaves `service-name` unset.

⚠ **Deliberately not wired to governed endpoint selection.** There is no per-query pick to
govern: the seed is frozen into a URI string once, and afterwards the driver's routing table
chooses nodes. `spring.governance.client.loadbalance.services[N].balancer` /
`request-failures` therefore have no effect on neo4j; its governance stops at the
protection policy (timeout / retries / breaker under the label `neo4j:<service-name|uri>`).
Recorded here so the absence reads as a decision, not a gap. Note also that the driver balances
only within a cluster (or a single 4.0+ instance, whose routing table names itself): independent
instances published under one name are not balanced — front them with a VIP/L4 or join them into
a cluster.

---

## 3. Per-key behavior reference

All keys live under `spring.neo4j.<name>.` — every entry is an instance, bound directly via
`conf.BindEach` (the prefix names the implementation; there is no `backend` discriminator),
not the absolute-property Pool rule.

### 3.1 Addressing & discovery

| Key | Type | Default | Behavior / interactions | Misconfiguration consequence |
|-----|------|---------|-------------------------|------------------------------|
| `driver` | string | — | Names the `Driver` bean that assembles the client. Empty inherits `spring.neo4j.default-driver`; when that is empty too, the single `Driver` bean in the container — fine while the bundled `DefaultDriver` is the only one; once the application registers its own `Driver`, an empty key is an ambiguity error, so name the bean to use. | Naming a missing bean → startup error. |
| `spring.neo4j.default-driver` | string | `""` | | Family-level key beside the entries (an instance cannot be named `default-driver`): the Driver bean every entry with an empty `driver` is built through. Set it once in the organization's baseline instead of on every entry; an entry's own `driver` overrides. | Typo → the first entry that inherits it fails at boot. A map under this key → boot error. |
| `uri` | string | — | **required** (`expr:"$ != ''"`). Scheme selects routing+encryption: `bolt`/`neo4j` plain, `neo4j+s`/`bolt+s` TLS, `+ssc` self-signed. ⚠ Host is replaced by the discovery seed when `service-name` is set (examples/load/wiring_test.go uses dummy `neo4j://0.0.0.0:0` on purpose). A routing scheme (`neo4j*`) is required with `service-name`. | Missing → bind error naming the instance; bad scheme → driver error at ctor; `bolt*` + `service-name` → bind-time Validate error. |
| `service-name` | string | — | Resolve the routing seed through a discovery backend, and keep the resolver behind the driver's `AddressResolver` fallback (§2.4). ⚠ Requires a routing scheme and a matching named backend bean. | Unregistered backend → boot error "neo4j: resolve service …"; direct scheme → Validate error. |
| `scheme` | string | — | Narrows discovery to endpoints of one transport scheme; only consulted with `service-name`. | — |
| `discovery` | string | — | Which registered backend resolves `service-name`. Cited by the entry itself; there is no family-wide fallback. | Unset or an unregistered name while service-name is set → boot error. |

### 3.2 Auth & connection pool

| Key | Type | Default | Behavior / interactions | Misconfiguration consequence |
|-----|------|---------|-------------------------|------------------------------|
| `username` | string | — | BasicAuth together with `password`/`realm`. ⚠ Empty `username` ⇒ NoAuth — anonymous connection. | Empty on an auth-enabled server → connectivity error on first query (or the fail-fast probe at boot when `ping=true`). |
| `password` | string | — | See above. | Wrong → error on first query (or the fail-fast probe when `ping=true`). |
| `realm` | string | — | Auth realm passed to BasicAuth. | — |
| `max-connection-pool-size` | int | 100 | Max connections per host (driver semantics). | Too low → `connection-acquisition-timeout` errors under burst. |
| `max-connection-lifetime` | duration | 1h | Retire-and-reconnect window. | — |
| `connection-acquisition-timeout` | duration | 1m | Max wait for a pooled connection. | Too low → spuriously failed queries under burst. |
| `ping` | bool | `false` | Startup connectivity probe: when true the ctor runs `HealthCheck` (`VerifyConnectivity`) once and fails the boot if unreachable, restoring fail-fast. Off by default so a server that is not up yet does not block startup. | `ping=true` against a down server → boot error "failed to verify neo4j connectivity …". |
| `ping-timeout` | duration | `1500ms` | Budget of the `ping` startup probe: one dial, TLS handshake, auth and a trivial request. Raise it only for a genuinely slow handshake; a server that is not up yet is a reason to leave `ping` off. | Too small → boot fails on a slow handshake; huge → slow boot when the server is down. |
| `health` | bool | `true` | Whether this instance contributes a `health.Indicator` (name `neo4j:<name>`) for the actuator's readiness/startup probes. Set false to keep the instance out of the aggregated health report. | `health=false` → no `neo4j:<name>` component in `/readyz`. |

### 3.3 TLS

| Key | Type | Default | Behavior / interactions | Misconfiguration consequence |
|-----|------|---------|-------------------------|------------------------------|
| `tls.ca-file` | string | — | CA bundle into `RootCAs`. ⚠ Only effective for `+s`/`+ssc` URI schemes — encryption is chosen by the scheme; `tls.enabled` is a shape-parity placeholder and does NOT turn encryption on ([applyTLS] comment). | Set with plain `bolt://` → silently ignored. |
| `tls.cert-file` / `tls.key-file` | string | — | Mutual-TLS client certificate (static provider). ⚠ Both together. | Unreadable/invalid → boot error "neo4j: load client certificate". |
| `tls.server-name` | string | — | Override peer name verification. | — |
| `tls.insecure-skip-verify` | bool | false | Skip verification. | Convenience only; obvious risk. |

### 3.4 Instrumentation

There are **no instrumentation config keys** (no level, no skip list, no argument cap): the
helpers' declaration is unconditional ([run.go]) and the signals are emitted by the
resilience layer; trace/metric ride the OTel globals starter-otel installs
(`spring.observability.*`).

Reconciliation: the 14 `value:"..."` tags in the starter (Config fields) are exactly the keys
above — `grep -rhoE 'value:"[^"]+"'` matches both ways.

---

## 4. Verification & fault drills

### 4.1 Health via actuator

```bash
curl -s :9370/readyz | jq .      # components include "neo4j:graph", "neo4j:analytics"
docker stop starter-neo4j        # indicator runs HealthCheck → component flips DOWN
curl -s :9370/readyz             # 503 OUT_OF_SERVICE
docker start starter-neo4j       # flips back UP on the next probe — no restart
```


### 4.2 Observability — what a declared operation emits

```bash
grep _app_neo4j_access app.log | tail -1
# db.system=neo4j db.operation=run status success duration_ms=...  (one per
# governed call; success with Cypher at Debug, plain success at Info, failure at
# Warn) — emitted by the resilience layer
curl -s :9464/metrics | grep -E 'db.client.(operation|attempt).duration|db.client.active_requests'
# call-level + attempt-level duration histograms + in-flight gauge, db.system=neo4j
# Jaeger (example-otel compose): span "executeQuery" with db.statement=<Cypher>
```

Counter-drill: call `neo4j.ExecuteQuery(ctx, c.Raw(), ...)` — no span, no metric, no access
log. That silence is the `Raw()` path, not a broken pipeline (§2.2).

### 4.3 Resilience drill (example-cloudnative / examples/load/source.go shape)

```properties
# NOTE: governance RULES go in conf/governance.properties, wired by the examples/load/wiring_test.go's source starter (source.go) (see cloud/governance/controlplane/source's USAGE).
spring.resilience.driver=default
spring.governance.client.resilience.rate-limit=5
```

```bash
go run ./example-cloudnative -manual   # self-asserts: burst of 15 → some admitted,
                                       # some rejected with resilience.ErrRateLimited
```

Fault injection (hot-reload, examples/load/source.go): add a rule in `conf/governance.properties` while the
load binary runs — e.g. `spring.fault.client.rules[0].service=neo4j:<service-name|uri>`
with `.rate=0.5` and `.error=timeout` — the error breakdown moves without restart.

### 4.4 Discovery drill

Register a backend bean (see examples/load/wiring_test.go/discovery.go), set
`spring.neo4j.graph.service-name=neo4j-cluster` with dummy `uri=neo4j://0.0.0.0:0`. Boot
logs `neo4j client initialized, uri=neo4j://127.0.0.1:7687` — the spliced seed, not the dummy.
With the static backend used by the examples/load/wiring_test.go there is nowhere to recover to when that instance
dies (it always reports the same address). With a real backend that republishes the cluster, the
routing driver calls `AddressResolver` after the seeded router fails, re-reads the routing table,
and continues without a restart (§2.4).

---

## 5. Troubleshooting

| Symptom | Likely cause | Fix |
|---------|--------------|-----|
| Boot fails "failed to verify neo4j connectivity" | Server unreachable / wrong credentials / TLS mismatch | Fail-fast probe runs only when `ping=true` (default off) [newClient]; fix connectivity or auth, or drop `ping` to defer the failure to first query. |
| Boot fails "neo4j: resolve service X" | `service-name` set but no backend registered under `discovery` | Register the backend (examples/load/wiring_test.go/discovery.go) or drop service-name. |
| Queries work but no spans/metrics/access log | Code reaches the driver through `Raw()` (or a driver it built itself) | Use the wrapper: `StarterNeo4j.ExecuteQuery`, or `Client.NewSession` and the handles it returns (§2.2); import starter-otel for real export. |
| No protection though governance is on | Same as above: the call did not go through the wrapper | Same as above. A managed transaction is also never re-run by the governance layer (§2.2). |
| TLS settings appear to do nothing | URI scheme is plain `bolt://`/`neo4j://` | Switch scheme to `neo4j+s://`/`bolt+s://`; tls.* only customizes trust for encrypted schemes [applyTLS]. |
| Discovery endpoint changed, client still dials the old address | One-shot resolution — no dialer hook in the driver | Rebuild/restart the client (§2.4); or front with mesh/sidecar LB. |

## 6. Design Health

| Metric | Value |
|--------|-------|
| Config keys | 15 instance keys + tls group (4) |
| Required | 1 (`uri`) |
| Quickstart external deps | 1 (Neo4j) |
| "Watch out" entries | 6 |

Design notes (audit ledger — rewritten for the wrapper, see §2.2):

- Governance is automatic for every call on the wrapper; only `Raw()` (or a driver the app
  built itself) is unguarded/unobserved. The earlier ledger called the opt-in helpers the
  "deepest reachable seam" because `neo4j.SessionWithContext` has unexported methods and no
  outside type can implement it — that argument is void: the wrapper does not implement the
  interface, it holds one and hands out its own `Session`/`Transaction`/`Result` types. The
  wrapper depends only on the slices of those interfaces it calls (named in client.go and
  result.go), which is also what lets resilience_test.go stand in fakes without a server.
  `neo4j.ExecuteQuery` stays a package-level `StarterNeo4j.ExecuteQuery[T]` because Go has no
  generic methods.
- Retry is deliberately narrowed inside transactions (`opKind`): a governance retry would
  re-run the whole thing as a NEW transaction, and an explicit transaction's COMMIT must not
  be re-issued. The driver's own transaction retry is pinned to zero (`MaxTransactionRetryTime`)
  so the two layers never multiply. A result fetch is never re-run either (the result keeps
  its first error). Timeout/breaker/limiter are unaffected.
- `tls.enabled` is a dead placeholder key here (scheme owns encryption) — candidate for a
  slimmer tls shape ([applyTLS]); one-shot discovery resolution (vs live re-resolution
  in every other client starter) is forced by the missing dialer hook (§2.4).
- Fail-fast probe is bounded by this starter's own `ping-timeout` key (config.go); it no longer
  borrows `socket-connect-timeout`.