# starter-ratelimit-redis Usage — Reference

Detailed usage reference. Overview: [README.md](README.md). Every behavior claim below is verified
against the starter source (`starter.go`, `config.go`), the counter implementation in
`cloud/redis` (the family's shared token-bucket store), the [governance wiring](../../cloud/governance/starter.go)
that makes the store reach the driver bean, and the self-asserting [examples/basic/wiring_test.go/](examples/basic/wiring_test.go)
(`examples/basic/wiring_test.go/check.sh`). Rate-limiting semantics themselves are documented in
`cloud/governance/dataplane/outbound/resilience` — everything below is this starter's increment.

**Activation**: any `spring.redis-ratelimit.*` key arms the starter's module. The
`redis-ratelimit` family names both the capability and the Redis implementation, and fixes the
single process-level instance. `spring.redis-ratelimit.client` names the
`*gredis.Client` bean (provided by starter-redigo under `spring.redis.<client>`) whose Redis
instance backs the counters. The starter contributes one `ratelimit.Provider` bean named
`redis`, exporting the algorithm `redis:token-bucket`. A rule selects it by naming that algorithm
(`limiter: redis:token-bucket`); with no provider exporting the name the document is refused at
apply time. Once selected, every executor in the process spends one Redis budget per scope —
across replicas, which an executor-local budget cannot do.

---

## 1. Complete worked project

Two HTTP "replicas" sharing one global token budget in Redis — the drill-ground for cross-replica
limiting. File tree (this is the checked-in examples/basic/wiring_test.go, verbatim):

```
demo/
├── go.mod
├── main.go
└── conf/
    ├── app.properties
    └── governance.yaml
```

**go.mod** (module deps that matter):

```
require (
    go-spring.org/spring                   v1.3.x
    go-spring.org/starter-redigo         latest
    go-spring.org/starter-ratelimit-redis  latest
)
```

**main.go**:

```go
package main

import (
    "go-spring.org/spring/gs"
    _ "go-spring.org/starter-redigo"
    _ "go-spring.org/starter-ratelimit-redis"
)

func main() { gs.Run() }
```

**web.go** — the application's entire limiting surface. The budget is a
`resilience.Policy` read from the governance rules, and the call goes through the executor:

```go
package main

import (
    "context"
    "errors"
    "net/http"

    "go-spring.org/cloud/governance/dataplane/outbound/resilience"
    "go-spring.org/spring/gs"
)

// The service label the handlers share; the rule in conf/governance.yaml is keyed
// by it, and it is the scope the budget is kept per.
const service = "ratelimit-redis:api"

func init() {
    gs.Provide(func(mgr *resilience.Manager) *gs.HttpServeMux {
        mux := http.NewServeMux()
        // Two handlers model two replicas: no shared in-process state. Both
        // spend the one Redis-backed counter store this process contributed.
        mux.Handle("/a/", serve(mgr.ExecutorFor("ratelimit-redis", service)))
        mux.Handle("/b/", serve(mgr.ExecutorFor("ratelimit-redis", service)))
        return &gs.HttpServeMux{Handler: mux}
    })
}

func serve(exec chain.Executor) http.HandlerFunc {
    return func(w http.ResponseWriter, r *http.Request) {
        err := exec.Execute(r.Context(), func(context.Context) error { return nil })
        switch {
        case err == nil:
            _, _ = w.Write([]byte("ok"))
        case errors.Is(err, resilience.ErrRateLimited):
            http.Error(w, "429 Too Many Requests", http.StatusTooManyRequests)
        default:
            http.Error(w, "executor error: "+err.Error(), http.StatusInternalServerError)
        }
    }
}
```

**conf/app.properties** — the complete, commented surface used above:

```properties
# --- redis client (owned by starter-redigo; the counters count through it) --
spring.redis.cache.backend=redigo
spring.redis.cache.addr=127.0.0.1:6379

# --- the starter's block -----------------------------------------------------
# client names the *gredis.Client bean that backs the shared counters (required).
spring.redis-ratelimit.client=cache

# --- governance rules (their own file, their own refresh channel) ------------
# (the file source is wired in source.go; no property key)
```

**conf/governance.yaml** — the budget itself, a policy, not starter config:

```yaml
spring:
  governance:
    driver: default
    client:
      resilience:
        services:
          - service: ratelimit-redis:api
            rate-limit: 2      # sustained 2/s
            burst: 5           # momentary allowance
```

A rule fully replaces `spring.governance.client.resilience` for the matched service (no field-wise merge), so the rule
carries every knob the service needs.

**Verify** (with a local Redis, e.g. `examples/basic/wiring_test.go/docker-compose.yml`):

```bash
go run . &
for i in $(seq 1 10); do curl -s -o/dev/null -w '%{http_code}\n' localhost:9090/a/; done
# first 5 (burst) → 200, rest → 429; /b/ draws from the SAME budget
```

The runnable [examples/basic/wiring_test.go/](examples/basic/wiring_test.go) asserts shared budget and refill; `examples/basic/wiring_test.go/check.sh` wraps it in
docker compose.

---

## 2. Assembly & timing

### 2.1 Bean lifecycle

```
import starter-redigo + starter-ratelimit-redis
  └─ gs.Module(gs.OnProperty("spring.redis-ratelimit"))
        └─ conf.Bind("${spring.redis-ratelimit}") → Config{Client}
             ├─ Config.Client is required (value tag + expr) — boot error names it
             └─ Provide func(client gs.Lazy[*gredis.Client]) (ratelimit.Provider, error)
                  (gs.TagArg(c.Client); the interface return type IS the bean type —
                   no .As[T]() is needed)

gs.Run()
  ├─ this store contributes the `redis:token-bucket` kind (bean of the same name)
  ├─ bean wiring: the *gredis.Client bean named by client is injected by name;
  │     NewClusterLimiter wraps its UniversalClient (a nil client is a ctor error)
  ├─ the resilience driver bean injects ratelimit.Provider, so every executor
  │     it builds spends this store — and the store itself instantiates because
  │     that driver needs it
  └─ on SIGTERM: nothing to release — the store holds no state of its own and
                 the redis client's Close belongs to starter-redigo
```

### 2.2 One Execute call, layer by layer

`exec.Execute(ctx, chain.Operation{}, fn)` with the rule `rate-limit: 2, burst: 5`:

1. The executor's rate-limit stage calls `Limiter.Allow(ctx, service, policy, 1)` — the executor
   charges every attempt, and the scope is the service the executor was built for.
2. Zero `RateLimit` short-circuits to an unlimited pass-through with **no Redis round-trip**. A lost
   rule therefore means no limiting at all: that is a governance-config symptom, not a store one.
3. The atomic Lua script runs entirely inside Redis on key `ratelimit:<scope>` (hash of `tokens` +
   `ts`): refill by `elapsed × rate` capped at `burst`, consume if enough, `HSET` the new state,
   `EXPIRE` the key to `ceil(burst/rate)+1` seconds (idle keys self-delete — abandoned budgets never
   leak).
4. The script answers 1 or 0. Because the state lives in Redis, every replica drawing on the same
   key shares one budget — the whole point of this starter.
5. A 0 comes back as `resilience.ErrRateLimited`; the caller answers 429 (the examples/basic/wiring_test.go/gateway do).
6. `Burst <= 0` defaults to `max(1, int(RateLimit))` inside the store.
7. A Redis outage makes `Allow` return an error: the executor logs it and lets the call through, so a
   broken counter backend degrades to no limiting rather than an outage.

### 2.3 What the store does NOT do

- It does not implement sliding windows: an `limiter: sliding-window` policy is refused when the
  document is applied (the store declares token-bucket support through
  `ratelimit.AlgorithmLimiter`), rather than silently counted as a bucket. The atomic script is what
  makes a shared budget correct, and a window does not map onto one script cheaply.
- It does not queue: `rate-limit-max-wait` is ignored and an over-limit unit is rejected immediately.
  Waiting for a token would mean polling Redis; keep queueing for the in-memory store.
- It keeps no metrics of its own — a rate-limited call shows up as `resilience.error_type=rate_limited` on the
  executor's observe layer.
- It does not adjudicate: rejecting over-limit calls and choosing open-vs-closed on a counter error
  are the executor's decisions.

---

## 3. Configuration reference

All keys live under `spring.redis-ratelimit` (exact-match, no relaxed forms). The
block's presence is what arms the starter; no other key belongs under it.

| Key | Type | Default | Behavior / interactions | Misconfiguration consequence |
|-----|------|---------|-------------------------|------------------------------|
| `client` | string | — | **Required.** Name of the `*gredis.Client` bean under `spring.redis.<client>`; checked before bean registration and injected with `TagArg(c.Client)` at construction. | Empty → boot fails naming the property; a name with no such bean → bean-wiring failure at boot. |

⚠ The rate-limit knobs (`rate-limit`, `burst`, `limiter`, `window`, `rate-limit-max-wait`) are NOT
starter config: they are `resilience.Policy` fields on the governance rule document, per service.

---

## 4. Verification & fault drills

### 4.1 Shared budget across "replicas"

```bash
for i in $(seq 1 10); do
  p=/a/; [ $((i%2)) -eq 1 ] || p=/b/
  curl -s -o/dev/null -w "%{http_code} " localhost:9090$p
done; echo   # exactly burst 200s interleaved across /a/ and /b/, rest 429
```

State in Redis:

```bash
redis-cli hgetall ratelimit:ratelimit-redis:api   # tokens + ts
redis-cli ttl ratelimit:ratelimit-redis:api       # ceil(burst/rate)+1
```

### 4.2 Burst + refill drill

With `rate-limit: 2, burst: 5`: drain the budget (5×200), then wait ~2.2s and confirm continuous
refill (`curl` loop → at least `rate × seconds` new 200s). The examples/basic/wiring_test.go automates exactly this.

### 4.3 Redis outage drill

Stop Redis (`docker compose stop redis`): every `Allow` errors and the executor allows the call, so
the endpoints keep answering 200 — a broken counter backend means no limiting, not an outage. Fix
Redis to restore enforcement.

### 4.4 Through starter-gateway

Nothing per route: with this starter configured, a route's budget is already shared by every gateway
replica, and the filter takes the budget only.

```properties
spring.gateway.route.api.filters=rateLimit(rate=100)
```

### 4.5 Smoke test

```bash
cd examples/basic/wiring_test.go && ./check.sh    # docker-gated: compose up redis, run self-asserting examples/basic/wiring_test.go
```

---

## 5. Troubleshooting

| Symptom | Likely cause | Fix |
|---------|--------------|-----|
| Boot fails naming `Config.Client` / `spring.redis-ratelimit.client` | the block is present but `client` is empty or missing | Set it to an existing `spring.redis.<name>`. |
| Boot fails while wiring the store (no bean named `<x>` of type `*gredis.Client`) | `client` names a redis instance that is not configured | Add `spring.redis.<x>` (or fix the name). |
| Different replicas limit independently | no store is contributed (each executor kept its private budget), or replicas point at different Redis instances | Configure this starter on every replica and point them at one Redis. |
| No limiting at all, everything 200 | the service's policy has `rate-limit: 0`, or Redis is unreachable (the executor fails open) | Set an explicit positive `rate-limit` in the rules file; check Redis. |
| The document is rejected with "does not support algorithm" | the rule asks for `limiter: sliding-window`, which this store refuses at apply time | Model the cap as `rate-limit`/`burst`, or keep sliding windows on the in-memory store. |
| Calls pile up instead of being rejected | `rate-limit-max-wait` is set but the shared store does not queue | Keep queueing for the in-memory store, or drop the knob. |
| An app whose document configures no rate limit has no limiting | with no matching rule, every executor is a pass-through | Give the label a rule with a positive `rate-limit`; this starter only moves the counters. |

---

## 6. Design Health

| Metric | Value |
|--------|-------|
| Config keys | 1 |
| Required | 1 (`client`) |
| Quickstart external deps | 1 (Redis) |
| "Watch out" entries | 2 (sliding window → token bucket, no queueing) |

Design suspects (for the audit ledger):

- RESOLVED (2026-09): the per-instance limiter registry is gone. At most one counter store exists in
  the container, and the container chooses it (none is contributed unless a backend starter does
  so), so the old failure modes — a driver name claimed twice, a route citing a driver name nobody
  registered, limiter state depending on wiring order across tests in one binary — no longer exist.
- The store's two documented limits (token bucket only, no queueing) are
  deliberate: the atomic script is what makes a shared budget correct. They are re-stated wherever
  the store is described so a caller cannot be surprised by them.
