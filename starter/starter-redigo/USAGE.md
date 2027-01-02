# starter-redigo Usage — Reference

Detailed usage reference. Overview: [README.md](README.md). All behavior claims are verified
against the current source (`starter.go`, `config.go`, `driver.go`, `client.go`, `conn.go`),
the family client `go-spring.org/cloud/redis`, and the runnable
[examples/basic/](examples/basic/) (plus the sibling examples `examples/discovery/` and
`examples/driver/`). **Redigo semantics (protocol commands, connection model, upstream behavior)
are [redigo's own documentation](https://github.com/gomodule/redigo)** — everything below is
go-spring's increment: config binding, governance chain, observability, discovery and extension
points.

**Activation**: any `spring.redis.<name>` entry declaring `backend=redigo`. Each claimed
entry creates one `*gredis.Client` bean named `<name>` plus a `cache.Cache` bean named
`redigo:<name>`; when `health` is `true` (the default) it also creates a `health.Indicator`
named `redigo:<name>`. The prefix is the CAPABILITY — callers inject the neutral cloud/redis
client — so the implementation is a value of the entry and another redis backend may share the
table.

---

## 1. Complete worked project

A service with a static pool, a discovery-backed pool, a user command interceptor, and the
cache façade (runnable equivalents live in [examples/basic/](examples/basic/) and
[examples/driver/](examples/driver/)). File tree:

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
    go-spring.org/cloud           latest   // cloud/redis family client and governance runtime
    go-spring.org/spring          v1.3.x
    go-spring.org/starter-redigo  latest
    go-spring.org/starter-actuator latest  // optional
    go-spring.org/starter-otel     latest  // optional
)
```

**main.go**:

```go
package main

import (
    "go-spring.org/spring/gs"
    _ "go-spring.org/starter-actuator"
    _ "go-spring.org/starter-otel"
    _ "go-spring.org/starter-redigo"
    _ "demo/service"
)

func main() { gs.Run() }
```

**service.go** — injected clients, an interceptor, and command execution:

```go
package service

import (
    "context"
    "fmt"

    "go-spring.org/cloud/cache"
    gredis "go-spring.org/cloud/redis"
    "go-spring.org/spring/gs"
)

type Service struct {
    // Always the family *gredis.Client: typed commands (Get/Set/...) live on it and
    // NewCommand covers raw commands. The cache.Cache bean named "redigo:main" exposes
    // the cache façade over the same instance.
    Main      *gredis.Client `autowire:"main"`
    Discovery *gredis.Client `autowire:"discovery"`
    Cache     *cache.Cache   `autowire:"redigo:main"`
}

// Setup runs after all beans are wired and before traffic starts (gs.Runner).
type Setup struct {
    Main  *gredis.Client `autowire:"main"`
    Cache *cache.Cache   `autowire:"redigo:main"`
}

func (s *Setup) Run(ctx context.Context) error {
    // Register interceptors before traffic; the LAST registered is OUTERMOST.
    s.Main.Use(func(next gredis.CommandHandler) gredis.CommandHandler {
        return func(ctx context.Context, b *gredis.CmdBase) error {
            if b.Cmd() == "GET" && len(b.Args()) == 1 && b.Args()[0] == "local:skip" {
                b.SetResult("served-locally", nil) // short-circuit: no span, no breaker permit
                return nil
            }
            return next(ctx, b)
        }
    })

    if _, err := s.Main.Set(ctx, "key", "value").Result(); err != nil {
        return err
    }
    v, err := s.Main.Get(ctx, "key").Result()
    if err != nil {
        return err
    }
    fmt.Println("get:", v)

    // Write through the cache façade (JSON-encoded, TTL in whole seconds).
    return s.Cache.Set(ctx, "user:1", "demo", 60)
}

func init() {
    gs.Provide(&Service{}).As[gs.Rooter]()
    gs.Provide(&Setup{}).As[gs.Runner]()
}
```

**conf/app.properties**:

```properties
# --- main instance: static address + startup probe ---------------------------
spring.redis.main.backend=redigo
spring.redis.main.addr=127.0.0.1:6379
spring.redis.main.ping=true
spring.redis.main.pool.max-active=20
spring.redis.main.pool.max-lifetime=2m

# --- discovery instance: addr ignored, each round picks an endpoint ----------
# Register a discovery backend named default first (see examples/discovery/discovery.go).
spring.redis.discovery.backend=redigo
spring.redis.discovery.service-name=redis-cluster
spring.redis.discovery.discovery=default
spring.redis.discovery.pool.max-lifetime=30s

# --- health -------------------------------------------------------------------
spring.redis.main.health=true

# --- actuator + otel ----------------------------------------------------------
spring.actuator.addr=:9370
spring.observability.service-name=demo
spring.observability.metrics.exporter=prometheus
```

**Verify** (isomorphic to [examples/basic/check.sh](examples/basic/check.sh)):

```bash
docker run -d -p 6379:6379 redis:7
go run .                          # ping fails boot on a bad address
curl -s :9370/readyz              # components include redigo:main, redigo:discovery
redis-cli GET key                 # "value" — read/written through the governed chain
curl -s :9370/metrics | grep db.client
grep _app_redis_access app.log    # one access record per call
```

---

## 2. Assembly & timing

### 2.1 Bean lifecycle

```
import starter-redigo
  └─ init():
       starter.Component("redigo", Kind("redis"), Claims("${spring.redis}", "redigo"))
       gs.Provide(func() Driver { return DefaultDriver{} }).Name("DefaultDriver")
  └─ gs.Module(OnProperty("spring.redis")) fires when any spring.redis.* key exists
        └─ conf.BindByBackend[Config](p, "${spring.redis}", "redigo")
             one Config per backend=redigo <name>
              ├─ r.Provide(newClient, ContextArg, ValueArg(name), ValueArg(c), TagArg(c.Driver))
              │      .Name(name).Destroy((*gredis.Client).Close)
              ├─ when health is true
              │    r.Provide(func(w *gredis.Client) *health.Indicator { ... }, TagArg(name))
              │      .Name("redigo:" + name)
              └─ r.Provide(*cache.Cache "redigo:<name>", TagArg(name))  // lazy; instantiated only when injected

gs.Run()
  ├─ newClient: RequireAny(addr, service-name) → d.CreateClient(ctx, name, c, runtime)
  │    DefaultDriver.CreateClient:
  │      label.ServiceLabel("redigo", service-name, addr) → TLS.BuildClient()
  │      → UsesDiscovery(service-name) ?
  │          runtime.DiscoveryChain(ctx, "redigo", discovery, service-name, scheme)
  │        : loadbalance.NewStaticPool(label, addr)
  │      → connpool.NewPool(Dial=dialRaw, MaxActive/MaxIdle/MaxLifetime, Validate=PING on borrow)
  │      → gredis.NewClient(runtime, ClientConfig{System:"redigo", Service, Picker, Pool, TimeoutRetry}, terminal)
  │      → client complete: identity, governance, observability and per-round addressing live
  │    when ping=true: w.Probe(ctx) (1-second budget, bypasses the executor); failure closes w and fails boot
  └─ SIGTERM → (*gredis.Client).Close: picker.Release (if implemented) → terminal.Close (pool) → exec.Close;
        Close is idempotent
```

A single `Client.Close` tears down the addressing chain, the connection pool and the executor;
freshness lives inside the discovery backend, so there is no per-pool watch to stop.

### 2.2 The command onion — folded per command

`Client` embeds the typed command surface (`Get`/`Set`/...); each command runs the current
`CommandHandler` chain when `Cmd.Result()` is called. Each `Use` wraps the existing chain
(**the last registered is outermost**):

```
user interceptors (CommandInterceptor; pipelines use the UseBatch batch interceptors)
  → handle / handleBatch: builds the operation identity (chain.DBOp)
    → chain.Run(exec, op, …, chain.AsSuccess(gredis.ErrNil))
      → observe (outermost: span, call/attempt duration histograms, access log)
      → resilience (limiter / breaker / timeout / retry loop; a retry re-drives the layers below)
      → loadbalance (per-round endpoint pick, excludes peers this call failed against, settles once)
      → fault (innermost; an injected error is not peer evidence)
      → terminal.Do / terminal.Batch (acquire a pooled connection for this round's address and run)
```

- **User interceptors outermost**: a layer can short-circuit without starting a span, writing an
  access-log line or consuming a breaker/limiter permit; it can rewrite ctx or arguments via
  `CmdBase.SetArg`, or merely observe the outcome. An observer-style layer that wants the command
  to count must call `next`. The command word cannot be rewritten.
- **Operation identity is built before the executor**: `handle` builds a `chain.Operation` through
  `cloud/redis`'s `operation` (`db.system`, `db.operation`, `db.statement`, …; see §2.3). One
  `Execute` — including every policy-driven retry — shares that identity, hence one span and one
  access-log line.
- **The executor owns emission and protection**: `observe` sits outside `resilience`; the
  resilience retry loop drives the inner layers; `loadbalance` picks the endpoint for **each round**
  — a retry re-picks, excluding peers this call already failed against — and settles the round
  outcome exactly once. `gredis.ErrNil` (a miss) is classified success via `AsSuccess`, so **a miss
  never trips the breaker**.
- Single-command interceptors (`Use`) and batch interceptors (`UseBatch`) are separate chains:
  layers from `Use` never see a pipeline. `Use`/`UseBatch` replace the client's chain fields
  directly, so register before traffic starts (e.g. in a bean constructor or `gs.Runner`).

### 2.3 One command through the onion: `c.Get(ctx, "key").Result()`

1. `c.Get(ctx, "key")` builds a `*Cmd[string]` (command `GET`, argument `key`, key position);
   `Result()` executes the current chain on the build-time ctx.
2. Your interceptor (if any) runs first; it may rewrite arguments or set a result to short-circuit.
3. `handle` builds the operation identity: span name `GET` (`Request.Action`), labels
   `db.system=redigo` and `db.operation=get` (lowercased command), and `db.statement=GET key`
   (command + first argument only — values are never logged; truncated to 512 bytes). A call with
   statement detail logs success at Debug, and `PING` also lowers its success log to Debug; the key
   rides span/log detail only, never a metric label.
4. In `chain.Run`, `observe` starts the span; `resilience` asks limiter/breaker permits and drives
   the timeout and retry loop; each round `loadbalance` picks an endpoint and the terminal acquires a
   pooled connection for it and runs `DoContext(ctx, "GET", "key")`.
5. A hit returns the bulk string scanned into `string` by `Cmd.Result()`; a miss maps to
   `gredis.ErrNil` (`redis: nil`); a server reply error is wrapped as `chain.AnswerError` (not
   endpoint-failure evidence) and returned verbatim.
6. `observe` emits: the span ends, `db.client.operation.duration` (whole call) and
   `db.client.attempt.duration` (per attempt) record, and the access log (tag
   `_app_redis_access`) writes fields such as `system`, `service`, `status`, `duration_ms`.

More:

- Commands outside the typed surface use `gredis.NewCmd[T](ctx, c.NewCommand("CMD", args...)).Result()`;
  `CmdBase.Result(ctx)` returns the raw pair and `gredis.Scan[T]` converts it.
- `PING` run as an ordinary command still emits span/metrics (success log at Debug); `Client.Probe`
  is a separate road that bypasses the governed chain and emits no span/metrics/access log (see §2.4).
- Pipelines: `pl := c.Pipeline(); g := pl.Get(ctx, "k1"); pl.Flush(ctx)`. The whole batch runs as
  **one governed call** (one `pipeline` operation, one span, one round, one peer); `max-batch-size`
  splits one write into consecutive chunks. A transport failure in a chunk stops the batch: the
  failing chunk's unanswered commands carry the failure (they may have executed), and every command
  of later chunks holds `gredis.ErrNotSent`. A miss inside a batch is a nil slot scanning to the
  type's zero value rather than `ErrNil`. Do not declare retry for a batch holding non-idempotent
  commands. `Flush`'s ctx bounds the whole batch.
- Single command vs pipeline: a single-command miss is distinguishable as `ErrNil`; in a pipeline a
  missing GET reads as `""`, indistinguishable from a real empty value.

### 2.4 One pooled connection's lifecycle

```
c.Get(ctx, "key").Result() — holds nothing between commands
  └→ each command: chain → per-round addressing picks the endpoint
       └→ connpool.Acquire(peer.Addr): idle conn for this endpoint? reuse (PING-validated after ≥1s idle)
            └─ else dial: TCP (bounded by ctx/connect-timeout) → TLS handshake → AUTH → SELECT db
       └→ run the command → success / server reply error: release (park); transport failure: discard
  └→ Client.Stats() reads live pool accounting
shutdown: Client.Close() (container destroy, idempotent) — addressing chain, connection pool, executor
```

`pool.max-active` is the per-ENDPOINT connection ceiling (N endpoints hold up to N×`pool.max-active`
connections); when an endpoint's budget is exhausted the borrower waits bounded by its context.
`Client.Probe` runs on the same `picker → terminal.Do` physical road (`PING`) with its own 1-second
budget and bypasses the executor.

---

## 3. Per-key behavior reference

All instance keys live under `spring.redis.<name>.`.

| Key | Type | Default | Behavior / interactions | Misconfiguration consequence |
|-----|------|---------|-------------------------|------------------------------|
| `backend` | string | — | **Required.** Only `redigo` entries are claimed by this starter. | Missing or another backend → entry not claimed. |
| `driver` | string | — | Names the `Driver` bean that assembles this instance. Empty inherits `spring.redigo.default-driver`; when that is empty too, the single `Driver` bean in the container — fine while the bundled `DefaultDriver` is the only one; once the application registers its own `Driver`, an empty key is an ambiguity error, so name the bean to use. | Named bean missing → boot error. |
| `spring.redigo.default-driver` | string | — | Family-level key on this implementation's own root, isolated from the shared `spring.redis` table (no reserved instance name): the Driver bean every entry with an empty `driver` is built through. Set it once in the organization's baseline instead of on every entry; an entry's own `driver` overrides. | Typo → the first entry that inherits it fails at boot. |
| `addr` | string | — | Static target. ⚠ At least one of `addr` / `service-name` required (`RequireAny`). | Neither → boot error; both with discovery → `service-name` wins and `addr` is ignored with a Warn; in mesh mode `addr` wins and `service-name` is ignored. |
| `service-name` | string | — | Discovery-resolved address; each round picks an endpoint, a retry re-picks and excludes failed peers; combined with `pool.max-lifetime` for connection recycling. | Backend unregistered or `discovery` unset → boot error. |
| `scheme` | string | — | Narrows discovery endpoints to one scheme. Only with service-name. | — |
| `discovery` | string | — | Which discovery backend (bean name) resolves service-name, via `outbound.Runtime.DiscoveryChain`. There is no family-wide fallback: the entry names its own backend. | service-name set but unset or naming no bean → boot error. |
| `password` | string | — | Dial password. | Wrong → first dial (or startup ping) fails. |
| `username` | string | — | Redis ACL username; appended as a `DialOption` only when non-empty. | Wrong → first dial fails. |
| `db` | int | 0 | `SELECT` runs inside `DialContext` on each fresh conn (`DialDatabase`), covered by the connect budget. | Out-of-range → dial fails. |
| `pool.max-active` | int | 10 | Per-ENDPOINT MaxActive (N endpoints hold up to N×this many connections); `<= 0` normalizes to 10. | Too low → wait latency, not errors. |
| `pool.max-idle` | int | 5 | Per-endpoint idle stack depth (MaxIdle); `<= 0` normalizes to 5. | Higher than max-active is pointless. |
| `pool.max-lifetime` | duration | 2m | Connection TOTAL age (not idle time); retired on release and reuse, never mid-use; 0 disables the cap. Short values smooth discovery traffic switching. | Very large + discovery → stale endpoints linger. |
| `max-batch-size` | int | 0 | Most commands one pipeline write carries on a connection; wider batches go out in consecutive chunks while the caller still sees one call; 0 sends the whole batch in one write. | Negative → bind error. |
| `timeout` | duration | 0 | Wall-time budget of the whole `Execute` (retries and backoff included) as one context deadline covering every stage. When 0, the static baseline adopts `Conservative`'s 3s; a pushed governance rule wins. | Too small → the call is cut off with `chain.ErrCallTimeout`. |
| `connect-timeout` | duration | 0 | Per-round **connection establishment** budget (pool wait, TCP dial, TLS handshake, AUTH/SELECT), travelling via `chain.RoundFrom` to the dial site and connpool; when 0, adopts `Conservative`'s 1s; it can only tighten. | Too small → slow healthy establishments fail; blackholed peers fast-fail as intended. |
| `retry-writes` | bool | false | Lifts the no-retry guard on write commands (and pipelines containing one): only when true does a governance `retry.*` re-send a write. | Off: retry rules do not re-run writes. On: duplicates are the configurer's responsibility. |
| `retry.*` | group | all 0 | Static retry baseline: `max-retries` (extra attempts; 0 = no retry), `initial-interval`, `multiplier`, `max-interval`, `randomization-factor`, `retry-budget` (label-level rules only; caps in-flight retries per executor). A pushed rule wins. | Writes need `retry-writes=true` to be retried; with it, retry on a non-idempotent command → repeated side effects. |
| `tls.*` | group | off | Shared `security.TLSConfig` block: `enabled`, `ca-file`, `cert-file`, `key-file`, `server-name`, `insecure-skip-verify`. | Partial config / unreadable cert → `TLS.BuildClient()` boot error. |
| `ping` | bool | false | Opt-in boot probe: `Client.Probe` dials one connection and runs one `PING` (1-second budget, bypasses the executor). ⚠ Off by default — the pool is lazy, so a bad address surfaces only on first command. | Expecting fail-fast without setting it → boot "succeeds", first request fails. |
| `health` | bool | true | Registers a `redigo:<name>` indicator (probe is `Client.Probe`); false keeps the pool out of aggregate health. | false → readiness silently excludes this pool. |

> Connect, read and write bounds belong to governance (`timeout` / `connect-timeout` on the instance),
> not to pool knobs. `connect-timeout` covers the WHOLE establishment — pool wait, TCP dial, TLS
> handshake and the AUTH/SELECT session init — because that is what "getting a usable connection"
> means; the driver keeps only transport-side floors (3s read/write), which a governed deadline
> overrides.

**Extension points**:

- `Client.Use(...gredis.CommandInterceptor)` / `Client.UseBatch(...gredis.BatchInterceptor)` — the
  per-command and batch onions; `CommandHandler` is `func(ctx context.Context, b *gredis.CmdBase) error`,
  last registered outermost.
- `Client.NewCommand(cmd, args...)` + `gredis.NewCmd[T]`/`gredis.Scan[T]` — the escape hatch beyond
  the typed command surface.
- A `Driver` **bean** — the assembly extension point. Interface:
  `CreateClient(ctx context.Context, name string, config Config, runtime *outbound.Runtime) (*gredis.Client, error)`.
  The bundled `DefaultDriver` registers unconditionally — a user Driver bean overrides nothing, the two
  coexist. Provide one whose constructor returns `StarterRedigo.Driver` and give it a name
  (`gs.Provide(func() StarterRedigo.Driver {...}).Name("corp")`; `examples/driver/`'s
  `AnotherRedisDriver` delegates to `DefaultDriver.CreateClient`). Two customization shapes: ADD
  (call `DefaultDriver.CreateClient` or embed `DefaultDriver`, then customize the returned
  `*gredis.Client` via its public API) or REPLACE (build your own and return it via
  `gredis.NewClient`; you own what the standard assembly would have done, including the `Picker`
  `Client.Probe` requires and resource teardown). Because the driver is a bean, a company driver can
  inject config bound from its own file keys at wiring time. Each entry selects its Driver by name:
  `spring.redis.<name>.driver = <bean-name>`; empty inherits `spring.redigo.default-driver` (a
  family-level key set once for every entry); when that is empty too, the single `Driver` bean in the
  container, which holds only while the bundled `DefaultDriver` is the only one; once the application
  registers its own `Driver`, both empty is a startup error. Naming a missing bean fails startup.

---

## 4. Verification & fault drills

### 4.1 Health via actuator

```bash
curl -s :9370/readyz            # redigo:main runs Client.Probe (one PING, 1s budget, bypasses the executor)
docker stop <redis>; curl -s :9370/readyz   # 503
```

### 4.2 Observe access log + spans

```bash
redis-cli SET probe 1
grep _app_redis_access app.log | tail -1
# one line at call end / on failure; the command summary field is db.statement (command + first arg, no values)
curl -s :9370/metrics | grep -E 'db_client|connpool'  # duration histograms, pool water levels
```

### 4.3 Discovery address recycling

With the `discovery` instance (`service-name` + `discovery=<backend-name>` + `pool.max-lifetime=30s`),
move/scale the backing Redis; `Stats()` (`Active`/`Idle`/`Endpoints`) shows conns recycling onto the
new endpoint within 30s — no restart, no client rebuild.

A discovery pool's strategy is governed, not hardcoded: `outbound.Runtime.DiscoveryChain` binds the
resolver to a governed `loadbalance.Chain` at construction (via
`runtime.LoadBalance.Chain(resolver, serviceLabel)`) registered under `redigo:<service-name>`, so
`spring.governance.client.loadbalance.services[N].balancer` / `request-failures` / `suspend-for` for
that label take effect (a rule change rebuilds the chain, so the next pick uses the new strategy).
Each round's outcome is settled exactly once into the balancer's tracker. Direct (`addr`-only) pools
use `loadbalance.NewStaticPool` and have no candidate set, so those keys are inert for them. See
`cloud/governance/README.md`.

### 4.4 Cache abstraction wiring

```go
_ = s.Cache.Set(ctx, "k", "v", 60)       // through the *cache.Cache façade; 60 = ttl seconds
var v string
err := s.Cache.Get(ctx, "k", &v)         // JSON-decoded into a pointer
```

A façade miss returns `cache.ErrMiss`; a raw command miss returns `gredis.ErrNil` — the boundary
maps one to the other in `cloud/redis/bytecache.go`. A value written via the façade is read back
through a raw `GET` as JSON bytes. `cache.ByteCache.SetBytes` treats a non-positive TTL as
no-expiry and appends `EX ttlSeconds` for a positive one.

### 4.5 Interceptor short-circuit drill

Hit the interceptor's key (`GET local:skip` in §1): the reply comes back with NO new
`_app_redis_access` line and no breaker permit consumed — proof the user layer sits outside both.
Calling `next` instead restores full instrumentation.

### 4.6 Ping drill

Set `ping=true` and a wrong `addr`: boot fails with "redis: startup ping failed".
Set it false: boot succeeds and the first command fails instead — the trade-off the key controls.

---

## 5. Troubleshooting

| Symptom | Likely cause | Fix |
|---------|--------------|-----|
| Boot OK, first command "connection refused" | pool is lazy; `ping` off | Set `ping=true` for fail-fast. |
| Boot fails "redis: startup ping failed" | addr/auth/TLS/discovery broken | It dials one bare conn and PINGs; fix connectivity. |
| Boot fails "one of addr/service-name required" | neither key set | Set exactly one. |
| Boot fails "instance routes by service-name but sets no discovery backend" | `service-name` set without `discovery`, or the name matches no bean | Set `discovery=<backend bean name>`. |
| Interceptor never runs | registered after commands ran (`Use` rewrites the chain without a lock; register before traffic) | Register in a bean constructor or `gs.Runner`. |
| Spans not linked to request trace | the caller's ctx has no parent span | Build the command from the request ctx that carries the trace. |
| No span/metric/log at all | starter-otel not imported | Import starter-otel to install providers. |
| Latency spikes, no errors | pool exhausted or endpoint wait | Raise `pool.max-active`; watch `Stats()`. |
| Custom driver's client has no governance/instrumentation | driver built its own client without `gredis.NewClient` | Return a client assembled by `gredis.NewClient` (or `DefaultDriver.CreateClient`). |
| Breaker trips on misses | It does not — `ErrNil` is classified success via `AsSuccess` | Look for real failures. |

## 6. Design Health

| Metric | Value |
|--------|-------|
| Config keys | 17 top-level keys (including embedded pool / timeout-retry / addressing / tls blocks) |
| Required | 1 (`addr` or `service-name`) |
| Quickstart external deps | 1 (Redis) |
| "Watch out" entries | 6 |

Current design notes:

- When `timeout`/`connect-timeout` are unset, the executor adopts `Conservative` floors of 3s/1s;
  a call never runs unbudgeted.
- The connect budget reaches connpool and the dial site via `chain.RoundFrom`; the static read/write
  timeouts (3s) are only transport floors.
- A static-address pool has no candidate set, so `spring.governance.client.loadbalance` is inert for it.
