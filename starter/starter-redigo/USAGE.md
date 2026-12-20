# starter-redigo Usage — Reference

Detailed usage reference. Overview: [README.md](README.md). All behavior claims are verified
against the starter source (`starter.go`, `config.go`, `pool.go`, `conn.go`, `driver.go`,
`health.go`, `bytecache.go`) and the runnable [examples/load/wiring_test.go/](examples/load/wiring_test.go/) — file:line spot-checks
in brackets. **Redigo semantics (the Do / connection-borrow model, reply helpers) are
[redigo's own documentation](https://github.com/gomodule/redigo)** — everything below is
go-spring's increment. Field layout deliberately mirrors starter-redigo single mode, so
switching between the two is an import + prefix change.

**Activation**: any `spring.redis.<name>` entry declaring `backend=redigo`. Each claimed
entry creates one `*StarterRedigo.Pool` bean named `<name>`, plus a health indicator named
`redigo:<name>` (controlled by `health`, default true). The prefix is the CAPABILITY —
callers inject the neutral cloud/redis Client — so the implementation is a value of the
entry and another redis backend may share the table.

---

## 1. Complete worked project

A service with a static pool, a discovery-backed pool, a user command interceptor, and the
cache façade. File tree:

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
    github.com/gomodule/redigo     latest
    go-spring.org/spring           v1.3.x
    go-spring.org/starter-redigo   latest
    go-spring.org/starter-actuator latest   // optional
    go-spring.org/starter-otel     latest   // optional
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

**service.go** — the borrow/Do pattern plus an interceptor:

```go
package service

import (
    "context"
    "time"

    "github.com/gomodule/redigo/redis"
    "go-spring.org/cloud/cache"
    "go-spring.org/spring/gs"
    "go-spring.org/starter-redigo"
)

type Service struct {
    // Always the governed *StarterRedigo.Client; DoContext runs one command,
    // so Get/GetContext/Stats/... are promoted unchanged.
    // Connections it hands out are instrumented Conns.
    Main      *StarterRedigo.Pool `autowire:"main"`
    Discovery *StarterRedigo.Pool `autowire:"discovery"`

    // Typed façade over the "main" pool — the *cache.Cache bean named "redigo:main".
    Cache *cache.Cache `autowire:"redigo:main"`
}

func init() {
    gs.Provide(func(s *Service) gs.Init {
        return func(ctx context.Context) {
            // Register interceptors in an Init (before the pool hands out
            // connections in anger); LAST registered = OUTERMOST layer (each Use wraps the ones before it).
            s.Main.Use(func(next StarterRedigo.CommandHandler) StarterRedigo.CommandHandler {
                return func(ctx context.Context, cmd string, args []interface{}) (interface{}, error) {
                    if cmd == "GET" && args[0] == "local:skip" {
                        return "served-locally", nil // short-circuit: no span, no breaker permit
                    }
                    return next(ctx, cmd, args)
                }
            })
        }
    })

    gs.Provide(func(s *Service) gs.Runner {
        return func(ctx context.Context) {
            // The canonical borrow/Do pattern.
            c := s.Main
            defer func() { _ = c.Close() }()
            if _, err := redis.String(c.(*StarterRedigo.Conn).DoContext(ctx, "SET", "key", "value")); err != nil {
                panic(err)
            }
            _ = s.Cache.Set(ctx, "user:1", "demo", time.Minute)
        }
    })
}
```

**conf/app.properties**:

```properties
# --- main pool: static address, fail-fast dial check ------------------------
spring.redis.main.backend=redigo
spring.redis.main.addr=127.0.0.1:6379
spring.redis.main.ping=true
spring.redis.main.pool-size=20
spring.redis.main.conn-max-lifetime=2m

# --- discovery pool: addr ignored, address picked per dial -------------------
spring.redis.discovery.backend=redigo
spring.redis.discovery.service-name=redis-cluster
spring.redis.discovery.conn-max-lifetime=30s

# --- instrumentation ---------------------------------------------------------
# Span + duration metric + access log are built in and unconditional; they are
# no-ops unless starter-otel installs providers.

# --- health -------------------------------------------------------------------
# default true; set false to keep a non-critical cache out of aggregate health
spring.redis.main.health=true

# --- actuator + otel ----------------------------------------------------------
spring.actuator.addr=:9370
spring.observability.service-name=demo
spring.observability.metrics.exporter=prometheus
```

**Verify**:

```bash
docker run -d -p 6379:6379 redis
go run .                          # ping fails boot on a bad address
curl -s :9370/readyz              # components include redigo:main, redigo:discovery
redis-cli GET key                 # "value" — written through the onion
redis-cli GET user:1              # JSON written via the cache façade
grep _app_redigo_access app.log   # one access record per Do
```

---

## 2. Assembly & timing

### 2.1 Bean lifecycle

```
import starter-redigo
  └─ gs.Module(OnProperty("spring.redis")) fires when any spring.redis.* key exists
        └─ conf.BindByBackend("${spring.redis}", "redigo") → one Config per backend=redigo <name>
              ├─ Provide(newClient).Name(<name>).Destroy((*gredis.Client).Close)
              │    ctor args: ContextProvider, Config (IndexArg 1)
              └─ if health → Provide health.Indicator named "redigo:<name>"

gs.Run()
  ├─ ctor newClient [starter.go]: RequireAny(addr|service-name) → driver lookup
  │   → d.CreateClient(ctx, name, c, center) (= NewClient): TLS build → discovery resolver →
  │     loadbalance chain (its Picker feeds the executor's addressing) → connpool.Pool
  │     → governance applied in the constructor: resilience executor with per-round addressing
  │   → one PING (ONLY if ping=true), AFTER assembly [starter.go]
  │   NOTE: there is NO separate InitMethod and nothing patches the pool afterwards [pool.go]
  ├─ your bean Inits may call Use (affects commands issued from then on)
  └─ SIGTERM → (*gredis.Client).Close: connpool.Close → exec.Close [pool.go]
```

A plain `Pool.Close` tears down the connection pool and the executor together; freshness lives
inside the discovery backend, so there is no per-pool watch to leak [pool.go].

### 2.2 The command onion — folded per command

`Client.Do` runs one command through the governed chain. Every command
runs the chain composed from the pool at that moment (`Client.Get` folds from the innermost, so
the FIRST layer ends up OUTERMOST [conn.go]):

```
user interceptors (last-registered outermost)
  → declaration layer (puts the command's identity on the ctx)
    → resilience executor (breaker / limiter / retry / timeout + emission)
      → addressing per round (pick endpoint, exclude failed peers)  [inside the retry loop]
        → acquire a pooled connection for the picked peer → the inner Do → Redis
```

Rationale (source comments [pool.go:205-211], [conn.go:44-53]):

- **User interceptors outermost**: a layer can short-circuit WITHOUT declaring an identity or
  consuming a breaker permit, rewrite ctx/cmd/args, or just observe the outcome. An
  observer-style layer that wants the command to count must call `next`.
- **Declaration outside the executor**: the identity reaches the executor, which emits from the
  one point that sees a whole call — so one Execute, including any retries the policy drives,
  shares a single span and one access-log line.
- **Executor innermost**: it derives the per-attempt context and gates the actual wire call.
  Its addressing stage picks the endpoint each round addresses — a retry re-picks, excluding
  the peers this call already failed against — and settles the round's outcome with the
  balancer's tracker exactly once.

Because the chain is read from the pool's live state per command, interceptors registered via
`Use` apply to commands issued after registration — no dialed-connection
carryover to reason about.

### 2.3 One command through the onion: `Do(ctx, "GET", "key")` on a hit

1. Your interceptor (if any) runs first; may rewrite or short-circuit.
2. The declaration layer puts the command's identity on the ctx: span named `GET`, labels
   `db.system`/`db.operation`, and a summarized argument `GET key` as `db.statement` (command +
   first arg only — values are never logged; bounded to 512 bytes [observe.go]). The key rides
   as span/log detail, never as a metric label, because keys are unbounded. ctx is the CALLER's
   context, so the span links to the request trace and an timeout can interrupt the call.
3. resilience layer asks the executor (service label `redigo:<addr-or-service-name>`,
   per pool [pool.go:190]) for a permit; on retry-able failures it re-drives the inner call.
4. The inner `Do` writes/reads Redis; a hit returns the bulk string.
5. `redis.ErrNil` (a miss) is classified success via the nil-as-success predicate
   [conn.go:201-204] — **a miss never trips the breaker**.
6. The resilience layer emits: the span ends, `db.client.operation.duration` (whole call) and
   `db.client.attempt.duration` (per try) record, and the access-log line (tag
   `_app_redigo_access`) emits with duration/status.

`Do` / `DoContext-with-timeout` carry no context: their spans are roots and an timeout cannot
interrupt them — prefer `DoContext` when either matters [conn.go:74-79]. `Send`/`Flush`/`Receive`
(pipelining) are left uninstrumented by design.

### 2.4 One pooled connection's lifecycle

```
client.Do (your code) — virtual, holds nothing
  └→ each command: chain → addressing picks the peer for this round
       └→ connpool.Acquire(peer.Addr): idle conn for that endpoint? reuse
            └─ else Dial it (credentials/TLS/SELECT db); failure is ConnectError-marked
       └→ run the command → release (park) or discard (failed)
  └→ conn.Close(): a no-op — nothing is held between commands
shutdown: Pool.Close() — connection pool, then the executor
```

`pool-size` is the per-ENDPOINT MaxActive (a pool serving N endpoints holds up to
N×pool-size connections); when an endpoint's budget is exhausted the acquirer waits
bounded by its context — size accordingly. `Send`/`Flush`/`Receive` (pipelining) return
as one governed call (one round, one peer, one span); Receive pops replies in order. Do not declare retry for a batch holding non-idempotent commands.

---

## 3. Per-key behavior reference

All keys live under `spring.redis.<name>.`.

| Key | Type | Default | Behavior / interactions | Misconfiguration consequence |
|-----|------|---------|-------------------------|------------------------------|
| `backend` | string | — | **Required.** Only `redigo` entries are claimed by this starter. | Missing or another backend → entry not claimed. |
| `driver` | string | — | Names the `Driver` bean that assembles this instance's pool. Empty inherits `spring.redigo.default-driver`; when that is empty too, the single `Driver` bean in the container — fine while the bundled `DefaultDriver` is the only one; once the application registers its own `Driver`, an empty key is an ambiguity error, so name the bean to use. | Named bean missing → boot error. |
| `spring.redigo.default-driver` | string | — | Family-level key on this implementation's own root, isolated from the shared `spring.redis` table (no reserved instance name): the Driver bean every entry with an empty `driver` is built through. Set it once in the organization's baseline instead of on every entry; an entry's own `driver` overrides. | Typo → the first entry that inherits it fails at boot. A map-shaped entry under `redigo` → boot error (`backend is required`). |
| `addr` | string | — | Static target. ⚠ Exactly one of `addr` / `service-name` required (RequireAny [starter.go:111]). | Neither → boot error; both → service-name wins, addr ignored. |
| `service-name` | string | — | Discovery-resolved address; `addr` becomes a label only. Per-dial endpoint pick + conn-max-lifetime recycling. | Unregistered backend → boot error. |
| `scheme` | string | — | Narrows discovery endpoints to one scheme. Only with service-name. | — |
| `discovery` | string | — | Which discovery backend resolves service-name. The driver resolves it itself via `center.Discovery().Get(c.Discovery)`. There is no family-wide fallback: the entry names its own backend. | Unset or an unregistered name while service-name is set → boot error. |
| `password` / `username` | string | — | Dial auth; username only appended when non-empty [pool.go:94-96]. | Wrong → first dial (or ping) fails. |
| `db` | int | 0 | `SELECT` executed on each fresh conn (non-zero only) [pool.go:125-131]. | Out-of-range → dial fails. |
| `pool-size` | int | 10 | MaxActive. `Wait:true` → borrowers block when exhausted. | Too low → latency, not errors. |
| `max-idle` | int | 5 | MaxIdle. | Higher than pool-size is pointless. |
| `conn-max-lifetime` | duration | 2m | MaxConnLifetime; short values smooth discovery traffic switching. | Very large + discovery → stale endpoints linger. |
| `tls.*` | group | off | Client TLS; keys mirror starter-redigo. | Partial → tls.Build boot error. |
| `ping` | bool | false | Opt-in boot probe: ONE PING through the full chain [gredis.NewHealth]. ⚠ Off by default — the pool is lazy, so a bad address surfaces only on first command. | Expecting fail-fast without setting it → boot "succeeds", first request fails. |
| `health` | bool | true | Registers `redigo:<name>` indicator; false keeps the pool out of aggregate health. | false → readiness silently excludes this pool. |

> Connect, read and write bounds belong to governance (`timeout` / `connect-timeout` on the instance), not to pool knobs. `connect-timeout` covers the WHOLE establishment — pool wait, TCP dial, TLS handshake and the AUTH/SELECT session init — because that is what "getting a usable connection" means; the driver keeps only transport-side floors (3s read/write), which a governed deadline overrides.

**Extension points**:

- `Pool.Use(...CommandInterceptor)` — the per-command onion above; first
  registered outermost; nil interceptor panics.
- - A `Driver` **bean** — the pool-assembly extension point. redigo injects the one each entry
  under `${spring.redis}` names into that pool. The bundled `DefaultDriver` registers
  unconditionally — a user Driver bean overrides nothing, the two coexist. Provide one whose
  constructor returns `StarterRedigo.Driver` and give it a name
  (`gs.Provide(func() StarterRedigo.Driver {...}).Name("corp")`; the
  examples/load/wiring_test.go's `AnotherRedisDriver` shows the delegate-then-customize shape). Two customization
  shapes in [driver.go](driver.go): ADD (call `NewClient`, then customize the Pool via its public
  API) or REPLACE (own the whole assembly via NewClient). Because the driver is a bean, a
  company driver can inject config bound from its own file keys at wiring time. Each entry
  selects its Driver by name: `spring.redis.<name>.driver = <bean-name>`. Empty inherits
  `spring.redigo.default-driver` (set once for every entry — an organization's baseline
  form for "all our redigo instances share a driver"); when that is empty too, the single
  `Driver` bean in the container, which holds only while the bundled `DefaultDriver` is
  the only one; once the application registers its own `Driver`, both empty is a startup
  error (two candidates) — name the bean and set `default-driver` once, or `driver` on the instances that should be
  built through it. Naming a missing bean fails startup. The module registers its
  implementation; the config selects which one is used.

---

## 4. Verification & fault drills

### 4.1 Health via actuator

```bash
curl -s :9370/readyz            # redigo:main runs HealthCheck (dials a bare conn and PINGs) [`health.go`]
docker stop <redis>; curl -s :9370/readyz   # 503
```

### 4.2 Observe access log + spans

```bash
redis-cli SET probe 1
grep _app_redigo_access app.log | tail -1
# op=set status ok duration=... ; "GET probe" appears in detailed level
curl -s :9370/metrics | grep -E 'redigo|db.client'   # duration histogram + in-flight gauge
```

### 4.3 Discovery address recycling

With the `discovery` instance (`service-name` + `conn-max-lifetime=30s`), move/scale the
backing Redis; `Stats()` (`ActiveCount`/`IdleCount`) shows conns recycling onto the new
endpoint within 30s — no restart, no client rebuild.

The pool's strategy is governed, not hardcoded: it is built with a suspension tracker and registered
under `redigo:<service-name|addr>` as `lbMgr.Chain(resolver, label)` is called (the
injected `*loadbalance.Manager` bean), so
`spring.governance.client.loadbalance.services[N].balancer` / `request-failures` / `suspend-for` for that label
**rebuild the chain from scratch** — the next dial runs the new strategy on a fresh balancer and
suspension tracker. The dialer feeds `Complete` with the dial
outcome, so `request-failures` evicts instances that keep refusing *connections*; per-command
failures belong to the resilience executor. Direct (`addr`-only) pools have no candidate set, so
these keys are inert for them. See `cloud/governance/README.md` §3.1.

### 4.4 Cache abstraction wiring

```go
_ = s.Cache.Set(ctx, "k", "v", time.Minute)
v, _ := redis.String(client.(*StarterRedigo.Conn).Do("GET", "k"))  // reads the JSON form
```

A façade miss returns `cache.ErrMiss`; the raw Do returns `redis.ErrNil` — the boundary maps
one to the other (this package's bytecache.go).

### 4.5 Interceptor short-circuit drill

Hit the interceptor's key (`GET local:skip` in §1): the reply comes back with NO new
`_app_redigo_access` line and no breaker permit consumed — proof the user layer sits outside
both. Calling `next` instead restores full instrumentation.

### 4.6 Ping drill

Set `ping=true` and a wrong `addr`: boot fails with "redis: startup ping failed".
Set it false: boot succeeds and the first command fails instead — the trade-off the key controls.

---

## 5. Troubleshooting

| Symptom | Likely cause | Fix |
|---------|--------------|-----|
| Boot OK, first command "connection refused" | pool is lazy; `ping` off | Set `ping=true` for fail-fast. |
| Boot fails "redis: startup ping failed" | addr/auth/TLS/discovery broken | It dials one bare conn; fix connectivity. |
| Boot fails "one of addr/service-name required" | neither key set | Set exactly one. |
| Interceptor never runs | registered after conns were dialed | Register from a bean Init before traffic [pool.go:151-157]. |
| Spans not linked to request trace | using `Do`/`DoContext-with-timeout` (root spans) | Use `DoContext` [conn.go:74-79]. |
| No span/metric/log at all | starter-otel not imported | Import starter-otel to install providers. |
| Latency spikes, no errors | pool exhausted + `Wait:true` | Raise `pool-size`; watch Stats(). |
| Custom driver's pool lacks instrumentation | driver built a raw pool | Return the wrapped Client from NewClient assembly; newClient re-attaches cfg only [starter.go:95-99]. |
| Breaker trips on misses | It does not — ErrNil is success | Look for real failures. |

## 6. Design Health

| Metric | Value |
|--------|-------|
| Config keys | 17 instance keys + tls group |
| Required | 1 (`addr` or `service-name`) |
| Quickstart external deps | 1 (Redis) |
| "Watch out" entries | 6 |

Design suspects (audit ledger): ~~`startup-ping` opt-in here but unconditional in starter-redigo~~
(fixed: the startup probe is gated on the `ping` key, default false);
the client exposes DoContext directly.
