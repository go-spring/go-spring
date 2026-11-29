# starter-neo4j Usage — Reference

Detailed usage reference. Overview: [README.md](README.md). All behavior claims are verified
against the starter source (`starter.go`, `config.go`, `client.go`, `command.go`, `driver.go`,
`health.go`) and the runnable examples ([example/](example/), [example-otel/](example-otel/),
[example-cloudnative/](example-cloudnative/), [example-load/](example-load/)) — file:line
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
    StarterNeo4j "go-spring.org/starter-neo4j"
)

type Service struct {
    // Always the wrapper type *StarterNeo4j.Client. It embeds the raw
    // neo4j.DriverWithContext, so every interface method is promoted and the
    // wrapper still satisfies the interface.
    Graph     *StarterNeo4j.Client `autowire:"graph"`
    Analytics *StarterNeo4j.Client `autowire:"analytics"`
}

func init() {
    gs.Provide(func(s *Service) gs.Runner {
        return func(ctx context.Context) {
            // Write + read through Query: it declares the operation and the
            // resilience layer emits span + metrics + access log, plus the
            // resilience guard. It takes the starter's *Client (the
            // instrumented counterpart of neo4j.ExecuteQuery).
            _, err := StarterNeo4j.Query(ctx, s.Graph,
                "MERGE (p:Person {name: $name}) SET p.age = $age RETURN p",
                map[string]any{"name": "alice", "age": 30},
                neo4j.EagerResultTransformer)
            if err != nil {
                panic(err)
            }
            // Typed single-value result via a transformer.
            n, err := StarterNeo4j.Query[int](ctx, s.Graph,
                "MATCH (p:Person) RETURN count(p)",
                nil, neo4j.SingleResultTransformer[int]())
            _ = n // 1
            _ = err

            // Manual session code: wrap it in the resilience guard yourself —
            // it is NOT protected automatically (see §2.3).
            err = StarterNeo4j.RunWithResilience(ctx, s.Analytics, func(ctx context.Context) error {
                sess := s.Analytics.NewSession(ctx, neo4j.SessionConfig{})
                defer sess.Close(ctx)
                _, err := sess.Run(ctx, "MATCH (p:Person) RETURN p.name", nil)
                return err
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
# --- governance: guard for Query / RunWithResilience ------------------------
# NOTE: governance RULES go in conf/governance.properties, wired by the example's source starter (source.go) (see cloud/governance/controlplane/source's USAGE).
spring.resilience.driver=default
spring.governance.client.resilience.rate-limit=100
spring.governance.client.resilience.max-retries=1
spring.governance.client.resilience.timeout=500ms
```

**Verify** (start Neo4j first — `docker run -d -e NEO4J_AUTH=neo4j/password -p 7687:7687 -p 7474:7474 neo4j:5`,
or use [example/docker-compose.yml](example/docker-compose.yml)):

```bash
go run .                          # boot fails fast if Neo4j is unreachable (needs ping=true; off by default)
curl -s :9370/readyz | jq .       # components include "neo4j:graph", "neo4j:analytics"
curl -s :9370/metrics | grep -E 'db.client.operation'   # per-query duration histogram
grep _app_neo4j_access app.log | tail -3   # one access record per Query call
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
                 [starter.go:67-69]

gs.Run()
  ├─ ctor newClient [starter.go:107]: log instance creation
  │   ├─ the entry's own `${discovery}` label rides on `c.Discovery` (no family-wide
  │   │  fallback); the driver reads that label and, if service-name is set and mesh off,
  │   │  runs resolveSeed itself → one eligible endpoint becomes the routing seed, its address
  │   │  spliced into the URI host [driver.go]; the same resolver also feeds the driver's
  │   │  AddressResolver fallback, so a routing client can re-find the cluster after the seed
  │   │  host dies. No loadbalance authority is involved: the seed is not a per-call pick
  │   ├─ optional Driver bean — none → bundled DefaultDriver (d == nil
  │   │  fallback [starter.go:113-115]); several coexist → the entry selects
  │   │  one by name: spring.neo4j.<name>.driver = <bean-name>; the default "?"
  │   │  injects the single Driver bean by type; naming a missing bean fails startup
  │   ├─ d.CreateClient(ctx, c, center) (auth + pool knobs + TLS) returns the *Client
  │   │  COMPLETE — identity (session + service label) and governance both applied
  │   │  [starter.go:123, driver.go:77]; center is the injected *governance.Runtime,
  │   │  handing out the resilience/fault authorities (the resilience manager is required)
  │   ├─ NewClient [client.go:96-103]: service = label.ServiceLabel("neo4j",
  │   │  ServiceName, URI) → center.ExecutorFor("neo4j", service) — the governed executor
  │   │  (clientfault.Manager.WrapClientExecutor over center.ResilienceClient().ExecutorFor); the center is always
  │   │  present (the resilience manager is required)
  │   └─ ping=true only: fail-fast HealthCheck (VerifyConnectivity on the raw driver),
  │      bounded by socket-connect-timeout or 5s; on failure the client is destroyed
  │      and the boot aborts [starter.go:134-145]
  ├─ readiness: indicator runs HealthCheck per probe [health.go:32-34]
  └─ SIGTERM → Destroy [client.go:115-120]: exec.Close →
      driver.Close(context.Background())
```

There is no `Init` hook: the wrapper is complete when `newClient` returns — governance is applied
inside the constructor (`NewClient`), not patched on afterwards. A probe failure destroys an
already-governed client (`Destroy`) rather than leaking the executor.

**Assembly extension point**: client assembly is owned by a `Driver` (interface,
`driver.go:66-68`). A company/umbrella starter may provide its own `Driver` as an **optional
container bean** (a `gs.Provide(func() StarterNeo4j.Driver{...})`, so it can inject config bound
from the properties file at wiring time); every instance under `spring.neo4j` is then built
through it. `CreateClient(ctx, c, center)` receives the injected `*governance.Runtime`; the driver
resolves the discovery backend itself from `center.Directory.Get(c.Discovery)` — the entry's
own `${discovery}` label rides on the config (there is no family-wide fallback), so no
pre-resolved backend is passed. When no such bean exists the
starter falls back to the bundled `DefaultDriver`
(`driver.go:71`) inside assembly (`starter.go:113-115`). An entry selects a specific Driver
bean with `spring.neo4j.<name>.driver = <bean-name>`; the default `?` means the single Driver
bean by type.

An unreachable server, or bad TLS material fails the boot — the process never reaches "serving"
with a dead Neo4j.

Teardown is named `Destroy`, not `Close`: `Close(context.Context)` is part of
`neo4j.DriverWithContext` and is promoted verbatim, so the wrapper still satisfies the interface
(and can be handed to `neo4j.ExecuteQuery`); `Destroy` is the separate gs lifecycle method
(client.go).

### 2.2 What instrumentation actually exists — and what does not

Be honest about the family asymmetry: **there is no transparent per-request instrumentation**.
neo4j-go-driver speaks the binary Bolt protocol, ships no official OpenTelemetry
instrumentation, and its `ExecuteQuery` is a package-level generic function — not a method on
the driver — so there is no transport/dialer/hook to intercept (starter.go:79-84 and
command.go:37-47 comments call this a documented gap, not an oversight). What exists:

| Helper | What it adds | Level |
|--------|--------------|-------|
| `StarterNeo4j.Query[T]` | the instrumented counterpart of `neo4j.ExecuteQuery`: the same query arguments, but taking the starter's `*Client` (not a raw driver) so the call always runs under that client's executor — declares the operation's identity, so the resilience layer emits the span + duration metrics + access log, plus the call-site resilience guard | opt-in, per call site |
| `StarterNeo4j.RunWithResilience` | wraps arbitrary session/transaction code in the resilience guard; pass it an operation built by `Operation` so the call also carries a declared identity (pass the zero `chain.Operation{}` for none) | opt-in |
| `StarterNeo4j.Operation` | builds a manual operation's identity (Cypher as `db.statement`); it does nothing else — pass it to `RunWithResilience` and the resilience layer emits the signals | opt-in |
| health indicator `neo4j:<name>` | `HealthCheck` (a `VerifyConnectivity` on the raw driver) per actuator probe | automatic (unless the instance sets `health=false`) |
| observe layer applied by the manager's executor (`resilience.WrapClientExecutor`) | the single emitter: span + `db.client.*` metrics + access log, read off the declared operation; outcome metrics (`resilience.*`) when no operation is declared | automatic once the helper is used |

`Query`'s span/metric/log are **not** emitted by the starter. The starter only declares the
operation ([observe.go]) and the resilience layer emits it — `NewClient` builds the client's
executor from the governance center (`center.ExecutorFor`, which wraps with
`resilience.WrapClientExecutor`), so the emitter is the one
point on the chain that sees a whole call, retries included. There is no config gate on the
declaration; the signals are no-ops on the OTel globals starter-otel installs, while the access
log always emits at the log package's native levels.

Emissions when `Query` is used:

- span: name = `op` (`"query"` for `Query`), attributes `db.system=neo4j`,
  `db.operation=<op>`, `db.statement=<Cypher, truncated at 512 bytes>`; the span is opened by
  the resilience emitter (kind internal) so it covers every attempt
- metrics: the call-level `db.client.operation.duration` histogram, the attempt-level
  `db.client.attempt.duration` histogram, and `db.client.active_requests` (in-flight gauge),
  all labeled with db.system/operation
- access log: one record per call under log tag `_app_neo4j_access` (`log.RegisterAppTag`)
  at native levels — error → Warn; success with the captured Cypher argument → Debug;
  plain success → Info

### 2.3 One query through the actual layers: `Query(... "MATCH ...")`

1. `Query` builds the operation's identity
   (`operation("query", query)`, [command.go:70]) and passes it **explicitly** to the
   executor — no span, gauge or log is touched here.
2. `Query` then runs the call through `resilience.Run(ctx, client.exec, op, fn)`
   [command.go:71]. `client.exec` is fixed at construction, so the call routes through the
   client's executor — rate limit / breaker / retry / bulkhead / timeout scoped to
   the service label `neo4j:<service-name|uri>` [client.go:93], and, because the executor was
   wrapped by `resilience.WrapClientExecutor`, the emitter reports the operation passed to it.
   `Query` accepts the starter's `*Client` only — a **raw** `neo4j.DriverWithContext` is not
   accepted at all, because a call outside the client is a call outside its governance.
3. The emitter opens the call span, then `neo4j.ExecuteQuery[T]` runs the Cypher (driver
   retries transient errors up to `max-transaction-retry-time` — driver semantics, see the
   [driver manual](https://neo4j.com/docs/go-manual/current/)).
4. The emitter records the call-level and attempt-level duration histograms, balances the
   gauge, ends the span, and emits the access-log record with the outcome.

Code that calls `neo4j.ExecuteQuery` directly, or drives `NewSession`/`session.Run` without
`RunWithResilience`/`Operation`, bypasses declaration and emission — unobserved and unguarded.
This is the documented cost of the missing seam (§6).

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
| `driver` | string | `?` | Names the `Driver` bean that assembles the client; `?` injects the single Driver bean by type. | Naming a missing bean → startup error. |
| `uri` | string | — | **required** (`expr:"$ != ''"`). Scheme selects routing+encryption: `bolt`/`neo4j` plain, `neo4j+s`/`bolt+s` TLS, `+ssc` self-signed. ⚠ Host is replaced by the discovery seed when `service-name` is set (example uses dummy `neo4j://0.0.0.0:0` on purpose). A routing scheme (`neo4j*`) is required with `service-name`. | Missing → bind error naming the instance; bad scheme → driver error at ctor; `bolt*` + `service-name` → bind-time Validate error. |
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
| `socket-connect-timeout` | duration | 5s | TCP connect timeout; ⚠ when `ping=true` also bounds the startup fail-fast probe (starter.go:134-145). | 0/negative silently falls back to 5s for the probe. |
| `max-transaction-retry-time` | duration | 30s | Driver-level transient-error retry budget. ⚠ Stacks with `spring.governance.*.max-retries` — two retry loops can multiply attempts. | Large value + governance retry → multiplied latency. |
| `ping` | bool | `false` | Startup connectivity probe: when true the ctor runs `HealthCheck` (`VerifyConnectivity`) once and fails the boot if unreachable, restoring fail-fast. Off by default so a server that is not up yet does not block startup. | `ping=true` against a down server → boot error "failed to verify neo4j connectivity …". |
| `health` | bool | `true` | Whether this instance contributes a `health.Indicator` (name `neo4j:<name>`) for the actuator's readiness/startup probes. Set false to keep the instance out of the aggregated health report. | `health=false` → no `neo4j:<name>` component in `/readyz`. |

### 3.3 TLS

| Key | Type | Default | Behavior / interactions | Misconfiguration consequence |
|-----|------|---------|-------------------------|------------------------------|
| `tls.ca-file` | string | — | CA bundle into `RootCAs`. ⚠ Only effective for `+s`/`+ssc` URI schemes — encryption is chosen by the scheme; `tls.enabled` is a shape-parity placeholder and does NOT turn encryption on (driver.go:143-145 comment). | Set with plain `bolt://` → silently ignored. |
| `tls.cert-file` / `tls.key-file` | string | — | Mutual-TLS client certificate (static provider). ⚠ Both together. | Unreadable/invalid → boot error "neo4j: load client certificate". |
| `tls.server-name` | string | — | Override peer name verification. | — |
| `tls.insecure-skip-verify` | bool | false | Skip verification. | Convenience only; obvious risk. |

### 3.4 Instrumentation

There are **no instrumentation config keys** (no level, no skip list, no argument cap): the
helpers' declaration is unconditional ([observe.go]) and the signals are emitted by the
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
# db.system=neo4j db.operation=query status success duration_ms=...  (only for
# StarterNeo4j.Query / Operation+RunWithResilience; success with Cypher at Debug,
# plain success at Info, failure at Warn) — emitted by the resilience layer
curl -s :9090/metrics | grep -E 'db.client.(operation|attempt).duration|db.client.active_requests'
# call-level + attempt-level duration histograms + in-flight gauge, db.system=neo4j
# Jaeger (example-otel compose): span "query" with db.statement=<Cypher>
```

Counter-drill: call `neo4j.ExecuteQuery` directly — no span, no metric, no access log. That
silence is the un-intercepted path, not a broken pipeline (§2.2).

### 4.3 Resilience drill (example-cloudnative / example-load shape)

```properties
# NOTE: governance RULES go in conf/governance.properties, wired by the example's source starter (source.go) (see cloud/governance/controlplane/source's USAGE).
spring.resilience.driver=default
spring.governance.client.resilience.rate-limit=5
```

```bash
go run ./example-cloudnative -manual   # self-asserts: burst of 15 → some admitted,
                                       # some rejected with resilience.ErrRateLimited
```

Fault injection (hot-reload, example-load): add a rule in `conf/governance.properties` while the
load binary runs — e.g. `spring.fault.client.rules[0].service=neo4j:<service-name|uri>`
with `.rate=0.5` and `.error=timeout` — the error breakdown moves without restart.

### 4.4 Discovery drill

Register a backend bean (see example/discovery.go), set
`spring.neo4j.graph.service-name=neo4j-cluster` with dummy `uri=neo4j://0.0.0.0:0`. Boot
logs `neo4j client initialized, uri=neo4j://127.0.0.1:7687` — the spliced seed, not the dummy.
With the static backend used by the example there is nowhere to recover to when that instance
dies (it always reports the same address). With a real backend that republishes the cluster, the
routing driver calls `AddressResolver` after the seeded router fails, re-reads the routing table,
and continues without a restart (§2.4).

---

## 5. Troubleshooting

| Symptom | Likely cause | Fix |
|---------|--------------|-----|
| Boot fails "failed to verify neo4j connectivity" | Server unreachable / wrong credentials / TLS mismatch | Fail-fast probe runs only when `ping=true` (default off) [starter.go:134-145]; fix connectivity or auth, or drop `ping` to defer the failure to first query. |
| Boot fails "neo4j: resolve service X" | `service-name` set but no backend registered under `discovery` | Register the backend (example/discovery.go) or drop service-name. |
| Queries work but no spans/metrics/access log | Code calls `neo4j.ExecuteQuery` directly, bypassing the seam | Swap to `StarterNeo4j.Query` / declare with `Operation` and run under `RunWithResilience` (§2.2); import starter-otel for real export. |
| No protection though governance is on | Session code not routed through `Query`/`RunWithResilience`, or a raw driver passed | Route through the helpers; always pass the `*Client` wrapper — the seam accepts only `*Client` [command.go:64]. |
| TLS settings appear to do nothing | URI scheme is plain `bolt://`/`neo4j://` | Switch scheme to `neo4j+s://`/`bolt+s://`; tls.* only customizes trust for encrypted schemes [driver.go:143-145]. |
| Discovery endpoint changed, client still dials the old address | One-shot resolution — no dialer hook in the driver | Rebuild/restart the client (§2.4); or front with mesh/sidecar LB. |

## 6. Design Health

| Metric | Value |
|--------|-------|
| Config keys | 15 instance keys + tls group (4) |
| Required | 1 (`uri`) |
| Quickstart external deps | 1 (Neo4j) |
| "Watch out" entries | 6 |

Design suspects (audit ledger — kept from the previous audit, plus new):

- Protection only via opt-in `Query`/`RunWithResilience` — direct session use is silently
  unguarded/unobserved. Audited again during the 2026-08-28 guard-unification pass and
  confirmed **SDK-blocked, not starter negligence**: `neo4j.SessionWithContext` contains
  unexported methods, so no wrapper outside the driver package can implement it (ruling out a
  guarded session from an overridden `NewSession`), and `neo4j.ExecuteQuery` is a package-level
  generic function (Go forbids type-parameterized methods, so it cannot be overridden on
  `*Client` either). The helpers are therefore the deepest reachable seam; governance applies
  automatically once they are used (no resilience flag). Covered by resilience_test.go.
- `Query` / `RunWithResilience` take the starter's `*Client` only, so a raw
  `neo4j.DriverWithContext` handed straight to `neo4j.ExecuteQuery` — the one remaining way to
  skip the seam — is unobserved and unguarded (command.go).
- `tls.enabled` is a dead placeholder key here (scheme owns encryption) — candidate for a
  slimmer tls shape (driver.go:143-145); one-shot discovery resolution (vs live re-resolution
  in every other client starter) is forced by the missing dialer hook (§2.4).
- Fail-fast probe reuses `socket-connect-timeout` as its bound — mixing "user's TCP budget"
  and "startup probe budget" in one key (starter.go:130-136).
