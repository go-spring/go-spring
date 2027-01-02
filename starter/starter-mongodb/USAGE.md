# starter-mongodb Usage — Reference

Detailed usage reference. Overview: [README.md](README.md). All behavior claims are verified
against the starter source (`starter.go`, `config.go`, `client.go`, `run.go`, `driver.go`) and the runnable examples ([examples/basic/](examples/basic/), [examples/discovery/](examples/discovery/),
[examples/governance/](examples/governance/), [examples/load/](examples/load/),
[examples/observability/](examples/observability/) — file:line spot-checks in brackets below). **MongoDB semantics
and the mongo-driver v2 API are [the driver's own
documentation](https://www.mongodb.com/docs/languages/go/go-driver/current/)** — everything
below is go-spring's increment.

**Activation**: any `spring.mongodb.*` key (the module is `OnProperty("spring.mongodb")`, a
prefix check). The `spring.mongodb` prefix names the implementation, so every
`spring.mongodb.<name>` entry is an instance and creates one `*StarterMongoDB.Client` bean
named `<name>` — a governed wrapper over `*mongo.Client`, see §2 — plus a health indicator
named `mongodb:<name>`. There is no `backend` discriminator.

---

## 1. Complete worked project

Two instances in one service — one dialed directly from its URI, one resolved through
discovery — plus health/actuator, otel, and governance. File tree:

```
demo/
├── go.mod
├── discovery.go
├── main.go
├── service.go
└── conf/
    └── app.properties
```

**go.mod** (deps that matter):

```
require (
    go.mongodb.org/mongo-driver/v2  v2.6.0
    go-spring.org/spring            v1.3.x
    go-spring.org/cloud             latest
    go-spring.org/starter-mongodb   latest
    go-spring.org/starter-actuator  latest   // optional: readiness + health
    go-spring.org/starter-otel      latest   // optional: real trace/metric export
)
```

**main.go**:

```go
package main

import (
    "go-spring.org/spring/gs"
    _ "go-spring.org/starter-actuator"
    _ "go-spring.org/starter-mongodb"
    _ "demo/service"
)

func main() { gs.Run() }
```

**discovery.go** — a company adapter registers its naming service once; here a static backend
keeps the demo self-contained (copied from [examples/discovery/discovery.go](examples/discovery/discovery.go)):

```go
package main

import (
    "go-spring.org/cloud/discovery"
    "go-spring.org/spring/gs"
)

func init() {
    gs.Provide(func() (discovery.Discovery, error) {
        return discovery.NewStaticDiscovery(
            discovery.Endpoint{Addr: "127.0.0.1:27017", Healthy: true},), nil
    }).Name("default")
}
```

**service.go** — inject the wrapper; every command is governed:

```go
package service

import (
    "context"

    "go-spring.org/spring/gs"
    "go-spring.org/starter-mongodb"
    "go.mongodb.org/mongo-driver/v2/bson"
)

type Service struct {
    // Always the wrapper type *StarterMongoDB.Client: Database and
    // Collection are wrapper types too, and each command method runs under
    // the governance executor. It is NOT injectable as a bare *mongo.Client.
    Main *StarterMongoDB.Client `autowire:"a"`   // direct URI
    Disc *StarterMongoDB.Client `autowire:"disc"` // discovery (service-name)
}

func init() {
    gs.Provide(func(s *Service) gs.Runner {
        return func(ctx context.Context) {
            coll := s.Main.Database("test").Collection("kv")
            _, _ = coll.InsertOne(ctx, bson.M{"key": "k", "value": "v"})
            // The discovery client round-trips the same way; its address
            // came from the backend, not the (dummy) URI host.
            _, _ = s.Disc.Database("test").RunCommand(ctx, bson.M{"ping": 1})
        }
    })
}
```

**conf/app.properties** — the complete surface actually used above:

```properties
# --- direct instance --------------------------------------------------------
spring.mongodb.a.uri=mongodb://127.0.0.1:27017
spring.mongodb.a.max-pool-size=100
spring.mongodb.a.min-pool-size=1
spring.mongodb.a.max-conn-idle-time=5m
spring.mongodb.a.server-selection-timeout=10s

# --- discovery instance -----------------------------------------------------
# The uri host is a non-resolvable dummy ON PURPOSE: service-name takes over
# addressing, so a successful connection proves discovery is wired.
# directConnection=true keeps the driver on the dialed seed instead of doing
# its own replica-set topology discovery (see §3.1 ⚠ note).
spring.mongodb.disc.uri=mongodb://nonexistent.invalid:27017/?directConnection=true
spring.mongodb.disc.discovery=default
spring.mongodb.disc.service-name=mongo-cluster
spring.mongodb.disc.server-selection-timeout=10s

# --- governance ----------------------------------------------------------
# Rules live in their own files, one per control-plane root, read by a file
# source and HOT-RELOADED. The root that consumes a source must be imported
# by the app (nothing aggregates the roots — the import graph is the scan):
#
#   import _ "go-spring.org/cloud/governance/controlplane/ratelimit"
#
# and the source is wired like examples/governance/source.go. A rule keys on
# the instance's label ("mongodb:<service-name or uri>") and the server
# command name (db.operation: insert, find, update, getMore, ...):
#
#   services[0].service=mongodb:mongodb://127.0.0.1:27017
#   services[0].rules[0].action.exact=insert
#   services[0].rules[0].rate-limit=5

# --- actuator + otel --------------------------------------------------------
spring.actuator.addr=:9370
spring.observability.service-name=demo
spring.observability.trace.exporter=otlp-grpc
spring.observability.trace.endpoint=127.0.0.1:4317
spring.observability.metrics.exporter=prometheus
spring.observability.metrics.port=9464
spring.observability.metrics.path=/metrics
```

**Verify** (start MongoDB first: `docker run -d -p 27017:27017 mongo:7`, plus a Jaeger/OTLP
collector on :4317 if you enable the trace exporter):

```bash
go run .                          # boot fails fast if the server is unreachable (startup ping; needs ping=true, off by default)
curl -s :9370/readyz | jq .       # components include "mongodb:a" and "mongodb:disc"
curl -s :9464/metrics | grep db.client   # the family's db.client.* series, db.system=mongodb
grep _app_mongodb_access app.log | tail -3   # one access record per command
# Jaeger UI (http://localhost:16686): spans named find/insert/..., attr db.system=mongodb
```

The runnable examples each self-assert their slice of this in `check.sh`:
[examples/basic/](examples/basic/) (HealthCheck + InsertOne/FindOne/UpdateOne),
[examples/discovery/](examples/discovery/) (discovery round-trip),
[examples/observability/](examples/observability/) (actuator health probes + OTel
metrics/traces + access log), [examples/governance/](examples/governance/) (hot-reloaded
timeout/retry, breaker and rate-limit rules) and [examples/load/](examples/load/) (shared
`loadtest` harness); any failure exits non-zero.

---

## 2. Assembly & timing

### 2.1 Bean lifecycle

```
import starter-mongodb
  └─ gs.Module(OnProperty("spring.mongodb")) fires when any spring.mongodb.* key exists
        └─ conf.BindEach("${spring.mongodb}") → one Config per <name> entry
              (the prefix names the implementation; every entry is an instance)
              ├─ Provide(newClient).Name(<name>).Destroy((*Client).Close)
              └─ Provide *health.Indicator named "mongodb:<name>" (actuator aggregates []*health.Indicator)

gs.Run()
  ├─ ctor newClient [starter.go]: ApplyURI → timeouts/pool/auth → TLS.BuildClient
  │   → newPickChain (discovery-backed pick chain when service-name is set, mesh off)
  │   → SetDialer(dialerWrapper): plain net.Dialer, or the chain's pick per new connection
  │   → mongo.Connect
  │   → NewClient(raw, cfg, runtime) [client.go]: serviceLabel = "mongodb:<service-name|uri>";
  │     exec = runtime.ExecutorFor("mongodb", label, nil, cfg.TimeoutRetry) — the four
  │     authorities in one executor (observe → resilience → fault; addressing is nil here)
  │   → ping=true only: fail-fast probe HealthCheck — raw.Ping, bypassing the executor
  ├─ readiness: mongodb:<name> indicator runs HealthCheck (raw.Ping) against the live server
  └─ SIGTERM → Close [client.go]: chain.Release (GuardCall closes the executor) → raw.Disconnect
      (the discovery chain holds no resources, so nothing discovery-related is released)
```

### 2.2 The seam: the wrapper owns the call

The mongo driver v2 exposes **no per-command hook**: its options carry only a
`CommandMonitor` (observe-only — the return value is ignored) and a `Dialer` (per connection),
and its execution path is a closed graph of concrete types (`*mongo.Client`, `*mongo.Collection`,
`*mnet.Connection`). So the starter reaches governance the way every other client starter
does — by owning the call. `Client`, `Database`, `Collection` and `Cursor` are wrapper
types in [client.go]; each method places its SDK call inside [run] (`run.go`), which is the
one seam they all share:

```go
o := chain.DBOp(ctx, g.prop, "mongodb", op, ns)  // op = server command, ns = "db.coll"
o.Service = g.service
o.Observe.Log.Tag = accessTag
_, err := chain.Run(ctx, g.exec, o, func(ctx context.Context, _ chain.Peer) (struct{}, error) {
    return struct{}{}, g.next.Run(ctx, kind, op, ns, fn)
})
```

Nothing is embedded — an embedded `*mongo.Client` would promote the raw methods past the
chain. The raw types stay reachable through `Raw()` on every wrapper for the sub-APIs the
wrapper does not cover (indexes, search indexes, GridFS, change streams, `Watch`, the
session-taking variants); whatever goes through `Raw()` is neither governed nor observed.

**What governance means here, authority by authority:**

| Authority | Per command | Note |
|---|---|---|
| observe | yes | span named after the command, `db.client.*`, `_app_mongodb_access` — the family's `DBOp` vocabulary |
| resilience: timeout | yes | per-command ctx deadline |
| resilience: retry | reads yes, **writes no** | see the two guards below |
| resilience: breaker | yes | a real per-command gate — evidence and action on the same call |
| resilience: rate limit | yes | per command, warm pool or not |
| client fault | yes | fires per round like every other backend |
| loadbalance / addressing | **no** | a replica set's server selection is the driver's own; endpoint selection rides the dial layer (§3.2) |

**Two retry guards**, both narrowing (`resilience.NoRetry`), built in because the driver's
semantics demand them:

1. **A write is never re-run by the governance layer** unless the instance sets
   `retry-writes=true`. The driver's own `retryWrites` deduplicates on the server by
   txnNumber; a governance retry re-runs the call as a NEW command, so an insert whose reply
   was lost would land twice. Writes are: insert, update, delete, findAndModify, bulkWrite,
   create, drop.
2. **Inside a transaction nothing is re-run**, reads included. The SDK re-runs the whole
   transaction callback on a transient error; a governance retry inside it would interleave
   with that. The transaction is seen through the SDK's own session ctx
   (`mongo.SessionFromContext(ctx).TransactionRunning()`), so it holds for any transaction,
   however started.

Reads outside a transaction follow the configured policy; by default the chain retries only
`net.Error`s, which the mongo driver's errors are not — so a retry rule needs `retry.retry-on`
to widen the class (or rely on the driver's own retryReads, which already covers transport
blips).

**Two deliberate departures from the SDK signatures.** Methods that return a result holder
— `FindOne`, `FindOneAndDelete/Replace/Update`, `RunCommand`, `Distinct` — return the
holder's error alongside it: the SDK keeps the failure inside the holder, where the chain
could not see it and a breaker would count a failed command as a success. And `FindOne` runs
the command at the call, not on `Decode`; `ErrNoDocuments` comes back as the error.

### 2.3 One command through the layers: `FindOne` on the direct instance

1. `coll.FindOne(ctx, filter)` is the wrapper's method; it builds the operation (`find`,
   statement `test.kv`) and enters the chain.
2. The chain's links run in order: fault decides whether this round is injected, the
   breaker admits or rejects, the limiter takes a permit, the timeout sets the ctx deadline,
   and the observe layer opens the span. A rejection returns here — `chain.ErrRateLimited`
   and friends — without a command being sent.
3. The round calls `raw.FindOne(ctx, filter)`; if the pool has no idle connection the driver
   dials through `dialerWrapper` — plain `net.Dialer`, or with `service-name` set, a pick from
   the discovery chain first ([starter.go]). That dial is not governed: it is the driver's
   connection establishment, not a command.
4. The reply closes the round: the span ends, `db.client.*` records the duration, one
   `_app_mongodb_access` record is emitted (failure Warn / success-with-statement Debug),
   and the breaker settles on the outcome. The wrapper returns the holder and its error.
5. A **reused pooled connection changes nothing** in steps 1–2 or 4 — governance is per
   command, not per connection.

---

## 3. Per-key behavior reference

Instance keys live under `spring.mongodb.<name>.` — every entry is an instance, bound
directly via `conf.BindEach` (the prefix names the implementation; there is no `backend`
discriminator). There are no observability keys — observation is unconditional (see §3.3).

### 3.1 Connection & addressing

| Key | Type | Default | Behavior / interactions | Misconfiguration consequence |
|-----|------|---------|-------------------------|------------------------------|
| `uri` | string | — | **Required** (expr `$ != ''`). Parsed by `ApplyURI`; the fields below override matching URI driver options whenever non-zero (or enabled), including fields with defaults: `dial-timeout` defaults to 10s, `max-pool-size` to 100, and `min-pool-size` is always applied (0); when `tls` is enabled the shared TLS block replaces the URI's TLS options wholesale. | Missing/empty → boot error at binding. |
| `username` | string | — | When non-empty, sets a `options.Credential` from username/password/auth-source/auth-mechanism [starter.go:147-154]. Empty → credentials come solely from the URI. | Setting username but forgetting password/auth-source → auth failure on first use (or at the startup ping when `ping=true`). |
| `password` | string | — | Part of the credential above. ⚠ Only effective together with `username`. | — |
| `auth-source` | string | — | Credential verification database, e.g. `admin`. ⚠ Only with `username`. | Wrong db → "Authentication failed" on first use (or at the boot ping when `ping=true`). |
| `auth-mechanism` | string | — | e.g. `SCRAM-SHA-256`; empty = driver negotiates. ⚠ Only with `username`. | Unsupported mechanism → error on first use (or at the boot ping when `ping=true`). |
| `dial-timeout` | duration | `10s` | Driver connection-establishment timeout (`SetConnectTimeout`, also the dialer's `net.Dialer` Timeout [starter.go:134-136,180,197]); 0 leaves the driver default in place. The startup probe's budget is `ping-timeout`. The governance baseline's `connect-timeout` is the embedded `resilience.TimeoutRetry` key (see the last row), independent of this one. A negative value is rejected at bind time. | Too small → connections time out on slow networks. |
| `server-selection-timeout` | duration | `0` | 0 = driver default (30s). How long the driver waits for a suitable server. A negative value is rejected at bind time. | Too small + discovery latency → "server selection timeout". |
| `max-pool-size` | uint64 | `100` | Max connections per server. 0 would mean "use default" — but the starter passes 100 explicitly when unset. | Too small → ops queue waiting for a pool slot. |
| `min-pool-size` | uint64 | `0` | Min pooled connections (always applied, even 0). | — |
| `max-conn-idle-time` | duration | `0` | 0 = no limit; e.g. `5m` prunes idle conns. ⚠ With `service-name`, a finite value recycles connections onto updated endpoints without a restart. A negative value is rejected at bind time. | `0` + discovery → conns linger on a removed endpoint until they break. |
| `service-name` | string | — | Resolve addressing via the registered discovery backend; a resolver-backed (Chain-`Pick`) dialer replaces the URI hosts per connection [starter.go:168-200]. ⚠ **Bypasses MongoDB's own topology discovery** (replica set / mongos) — the driver dials whatever the naming service hands out; pair with `directConnection=true` in the URI ([config.go:75-82]). Ignored in mesh mode (sidecar owns discovery+LB). | Without `directConnection=true` on a replica-set URI → "no such host"/topology errors; the dummy-URI trick only proves discovery when the resolver/chain is actually consulted. |
| `scheme` | string | — | Narrows discovery endpoints to one transport scheme (e.g. `tls`). Only consulted when service-name is set. | — |
| `discovery` | string | — | Which registered discovery backend resolves service-name. Cited by the entry itself; there is no family-wide fallback. | Unset or an unregistered name while service-name is set → boot error. |
| `tls.*` | group | off | Shared `security` block (enabled/ca-file/cert-file/key-file/server-name/insecure-skip-verify); `TLS.BuildClient` error fails the boot [starter.go:155-164]. Enabled=false → no TLS unless the URI itself requests it (`mongodb+srv://` / `tls=true`). | Partial config → boot error "mongodb: build TLS". |
| `ping` | bool | `false` | Startup connectivity probe: when true the ctor pings the server once (`HealthCheck`) and fails the boot if unreachable, restoring fail-fast. Off by default so a server that is not up yet does not block startup — connectivity problems surface on first use. | `ping=true` against a down server → boot error `mongodb: ping <uri>: ...`. |
| `ping-timeout` | duration | `1500ms` | Budget of the `ping` startup probe: one dial, TLS handshake, auth and a trivial request. Raise it only for a genuinely slow handshake; a server that is not up yet is a reason to leave `ping` off. | Too small → boot fails on a slow handshake; huge → slow boot when the server is down. |
| `health` | bool | `true` | Whether this instance contributes a `health.Indicator` (name `mongodb:<name>`) for the actuator's readiness/startup probes. Set false to keep the instance out of the aggregated health report. | `health=false` → no `mongodb:<name>` component in `/readyz`. |
| `retry-writes` | bool | `false` | Lifts the governance layer's no-retry guard on write commands (insert/update/delete/findAndModify/bulkWrite/create/drop). Off by default: the driver's own retryable writes are server-idempotent by txnNumber, a governance retry is a NEW command — an insert whose reply was lost would land twice. | `true` + a non-idempotent write + a retry rule → duplicate writes. The configurer owns idempotency. |
| `timeout`, `connect-timeout`, `retry.*` | group | conservative floor | The static timeout/retry baseline every command runs under when no pushed rule names the instance's label; a pushed rule wins. Same shape as every other client starter ([resilience.TimeoutRetry]). | — |

### 3.2 Resilience / fault (governance rule files, not under the instance prefix)

Policy keys live in the governance rule documents, one file per control-plane root, read by a
file source and hot-reloaded (see [examples/governance/source.go](examples/governance/source.go)
for the wiring). **A root must be imported by the app** — nothing
aggregates them; Go's import graph is the component scan:

```go
import (
    _ "go-spring.org/cloud/governance/controlplane/ratelimit"
    _ "go-spring.org/cloud/governance/controlplane/circuitbreaker"
    _ "go-spring.org/cloud/governance/controlplane/timeoutretry"
    _ "go-spring.org/cloud/governance/controlplane/fault"
)
```

Rules key on two coordinates the wrapper declares on every call: the instance's label
`mongodb:<service-name|uri>` and the server command name as `db.operation` (`insert`, `find`,
`update`, `delete`, `getMore`, `aggregate`, `count`, `distinct`, `findAndModify`, `drop`,
`create`, `ping`, `listDatabases`, `listCollections`, `runCommand`, `bulkWrite`). A rule
manifests **per command**: a breaker opens on command failures and rejects the next call
without a round trip; a rate limit caps commands per second whatever the pool state; a fault
injection fires per round. The two retry guards of §2.2 always apply on top of a rule.

The static baseline on the instance — `timeout`, `connect-timeout`, `retry.*` (the embedded
`resilience.TimeoutRetry`) — is what a command runs under when no pushed rule names the
label; a pushed rule wins.

**Endpoint selection is governed by the same label, at the dial layer.** In discovery mode
the chain is built with a suspension tracker and registered under `mongodb:<service-name|uri>`
as `lbMgr.Chain(resolver, label)` is called, so
`spring.governance.client.loadbalance.services[N].balancer` (round_robin / least_conn /
consistent_hash / weighted / random / p2c), the `zone-aware` switch, and
`request-failures` / `suspend-for` **rebuild the chain from scratch** — the next dial runs the
new strategy on a fresh balancer and suspension tracker, no restart and no re-dial of
existing connections. Direct (URI-only) instances have no candidate set, so these keys are
inert for them. ⚠ The dialer's only outcome signal is the dial itself, so `request-failures`
evicts instances that keep refusing *connections*; per-command outcomes feed the breaker
above, not the picker. `consistent_hash` and `zone-aware` need an input the application
states per call — `chain.Options.HashKey` and `chain.Options.Zone`, bound with
`chain.WithOptions` — but MongoDB's chain is picked at connection dial, where no caller
options are read, so here they fall back: `consistent_hash` behaves as round-robin and
`zone-aware` passes through to the base strategy. See `cloud/governance/README.md` §3.1.

### 3.3 Observability

There are **no per-module observability config keys** (no level, no skip list, no argument
cap): observation is always on. Every wrapped command declares a `db` operation for the
framework's single emitter — the same one every other client starter uses — so there is no
module-local bridge. Trace and metric ride the OTel globals that starter-otel installs
(`spring.observability.*`); without starter-otel they are no-ops.

Vocabulary is the family's (`chain.DBOp`): bounded `db.system=mongodb` + `db.operation=<command>`
labels; the namespace (`db.coll`) as `db.statement` on the span and the log only, never a
metric label; the span named after the command; `status` / `duration_ms` /
`resilience.error_type` on the access record. Only the calls you make are observed — the
driver's own housekeeping commands (`hello`, heartbeats) are not, unlike a CommandMonitor.

There is no `driver` key — this starter has no driver registry ([driver.go]).

---

## 4. Verification & fault drills

### 4.1 Health via actuator

```bash
curl -s :9370/readyz | jq .      # components include "mongodb:a", "mongodb:disc"
docker stop <mongo>              # indicator runs HealthCheck (client.Ping) → component flips DOWN
curl -s :9370/readyz             # 503 OUT_OF_SERVICE
docker start <mongo>
```

The indicator is contributed per instance by default ([starter.go:92-98]); set the
instance's `health=false` to skip it.

### 4.2 What observation actually emits

```bash
curl -s :9464/metrics | grep db.client
# db.client.operation.duration...{db.operation="find",db.system="mongodb",status="ok"}
# db.client.active_requests{db.operation=...,db.system="mongodb"}
grep _app_mongodb_access app.log | tail -1
# system=mongodb service=mongodb:<uri> db.operation=find db.statement=test.kv status=ok duration_ms=1.2 ...
```

- Spans: named after the server command (`find`, `insert`, `getMore`), kind Internal,
  attributes `db.system=mongodb`, `db.operation=<command>`, `db.statement=<db.coll>`
  (truncated at 512 bytes). Metric labels are `db.system` + `db.operation` + `status`;
  `db.statement` never becomes a label.
- The startup ping is NOT observed — it bypasses the executor on purpose (a readiness check
  must reflect the backend, not the breaker).

### 4.3 Per-command rate limit drill (examples/governance)

`conf/ratelimit.properties` starts with `rate-limit=0` for `find` (the stage disabled); while
the app runs the example pushes a rule capping `find` at 2/s, sleeps 1.1s to let the token
bucket fill, then issues 15 `FindOne` calls and asserts at least one comes back as
`chain.ErrRateLimited` — the rejection happens before any command is sent, whatever the pool
state. The original rule file is restored at the end. Rule files hot-reload without a restart.

### 4.4 Breaker + timeout drill (examples/governance)

`conf/timeoutretry.properties` starts with a 2s timeout and one retry for all commands;
`conf/breaker.properties` starts with an error threshold of 100 and a 1s open duration. While
running, the example pushes a `timeout=100ms`, no-retry rule and asserts a slow `FindOne`
(with a `$where` `sleep(500)`) fails with `chain.ErrCallTimeout`; it then pushes a breaker rule
with threshold 1, and the same slow query fails fast with `chain.ErrCircuitOpen` (never
reaching MongoDB); resetting the breaker rule and restoring the timeout lets calls succeed
again. Rule files hot-reload without a restart.

### 4.5 Discovery address recycling

Scale/move the backing instance; every **new** connection asks the resolver-backed
`loadbalance.Chain` for a live endpoint. With `max-conn-idle-time=5m` the pool fully migrates
within that window without a restart. Verify via `_app_mongodb_access` records or by stopping
the old endpoint and watching `mongodb:<name>` health stay UP.

---

## 5. Troubleshooting

| Symptom | Likely cause | Fix |
|---------|--------------|-----|
| Boot fails `mongodb: ping <uri>: ...` | Unreachable server / wrong credentials / TLS mismatch — the fail-fast ping runs only when `ping=true` (default off) | Fix connectivity/credentials; `ping-timeout` bounds the probe; or drop `ping` to defer the failure to first use. |
| Boot fails at binding on `uri` | `uri` empty — it is expr-validated non-empty | Set `spring.mongodb.<name>.uri`. |
| Boot fails "build TLS" / "build discovery resolver" | Partial `tls.*` config; `discovery` names nothing registered | Complete the security block; register the backend as a named discovery bean. |
| Discovery client errors "no such host" / topology errors | `service-name` bypasses driver topology discovery | Add `directConnection=true` to the URI, or drop service-name for replica-set/mongos URIs. |
| Ops fail with `ErrRateLimited` under burst | A rate-limit rule on the instance's label | Raise the rule's `rate-limit`, or drop the rule. Per command — pool size is irrelevant. |
| A rule has no effect | The control-plane root that consumes the source is not imported | `import _ "go-spring.org/cloud/governance/controlplane/<root>"` (§3.2). |
| A write is never retried though a rule says so | By design — contract 1 (§2.2) | Set `retry-writes=true` on the instance and own idempotency. |
| A read inside a transaction is never retried | By design — contract 2 (§2.2) | The SDK retries the whole transaction callback; nothing to configure. |
| `coll.FindOne(...)` returns an error with a non-nil result | The wrapper returns the holder's error alongside it (§2.2) | Check `err` first; `ErrNoDocuments` means no match. |
| Method X missing on `Collection` | Not in the wrapped subset (indexes, GridFS, `Watch`, session variants) | `coll.Raw().X(...)` — ungoverned and unobserved. |
| No spans/metrics though commands work | starter-otel not imported — signals ride the OTel globals | `_ "go-spring.org/starter-otel"` + `spring.observability.*`. |
| Injecting `*mongo.Client` fails | The bean is the wrapper `*StarterMongoDB.Client` | Autowire the wrapper type. |

---

## 6. Design Health

| Metric | Value |
|--------|-------|
| Config keys | 19 instance keys + tls group |
| Required | 1 (`uri`) |
| Quickstart external deps | 1 (MongoDB) |
| "Watch out" entries | 4 (directConnection, write-retry guard, transaction guard, Raw() is ungoverned) |

Design notes (audit ledger):

- `service-name` silently disables driver topology discovery and needs the user's
  `directConnection=true` cooperation — the starter cannot inject it itself (URI is opaque).
- Health indicator is per instance and can be disabled with `health=false`; the startup probe is
  the opposite default — off unless `ping=true`.
- Governance is per command through the wrapper (2026-12-01). The earlier dial-layer design —
  and before it the command-monitor bridge — was replaced: the driver's only per-command hook
  is the observe-only `CommandMonitor`, its `Deployment` seam is deprecated and sees only
  server selection, so owning the call was the one seam left. The wrapped subset is the
  client/database/collection commands plus `Cursor`; indexes, search indexes, GridFS, change
  streams and `Watch` are `Raw()` by decision, not omission.
- The two retry guards (writes, transactions) are narrowing and unconditional; they are the
  driver's semantics, not a policy choice. `retry-writes` lifts the first by the configurer's
  declaration.
- The health indicator Provide relies on `gs.TagArg(name)` to fetch the wrapper by bean
  name — correct today, but a second Client-typed bean family would make the tag ambiguous.
