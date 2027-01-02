# starter-ratelimit-redis Usage — Reference

[English](USAGE.md) | [中文](USAGE_CN.md)

Detailed usage reference. Overview: [README.md](README.md). Every behavior claim below is verified
against the current source (`starter.go`, `config.go`), the token-bucket store in
`cloud/redis` (`ratelimit.go`), the `Provider` collection in
[`ratelimit` capability](../../cloud/governance/capability/ratelimit/factory.go), and the
self-asserting [examples/basic/](examples/basic/) (`examples/basic/check.sh`). Rate-limiting
semantics themselves are documented in `cloud/governance/capability/ratelimit` and
`cloud/governance/dataplane/outbound/resilience` — everything below is this starter's increment.

**Activation**: any `spring.redis-ratelimit.*` key arms the starter's module. The
`redis-ratelimit` family names both the capability and the Redis implementation, and fixes the
single process-level instance. `spring.redis-ratelimit.client` names the
`*gredis.Client` bean (provided by starter-redigo under `spring.redis.<client>`) whose Redis
instance backs the counters. The starter contributes one `ratelimit.Provider` bean named
`redis` (concrete type `*gredis.RateLimitProvider`, registered via `.As[ratelimit.Provider]()`)
exporting the algorithm `redis:token-bucket`. A rule selects it by naming that algorithm
(`limiter: redis:token-bucket`); with no provider exporting the name the document is refused at
apply time. Once selected, every executor in the process spends one Redis budget per scope —
across replicas, which an executor-local budget cannot do.

---

## 1. Complete worked project

Two HTTP "replicas" sharing one global token budget in Redis — the drill-ground for cross-replica
limiting. File tree (the checked-in example):

```
demo/
├── go.mod
├── main.go
├── server.go
├── source.go
└── conf/
    ├── app.properties
    └── ratelimit.properties
```

**go.mod** (module deps that matter):

```
require (
    go-spring.org/cloud                   latest
    go-spring.org/spring                  v1.3.x
    go-spring.org/starter-http            latest
    go-spring.org/starter-redigo          latest
    go-spring.org/starter-ratelimit-redis latest
)
```

**main.go** — the budget is a `ratelimit.Policy` read from the governance rules, and the call goes
through the executor:

```go
package main

import (
    "context"
    "errors"
    "net/http"

    "go-spring.org/cloud/governance/dataplane/outbound"
    "go-spring.org/cloud/governance/dataplane/outbound/chain"
    "go-spring.org/cloud/governance/dataplane/outbound/resilience"
    "go-spring.org/cloud/smoke"
    "go-spring.org/spring/gs"
    StarterHTTPServer "go-spring.org/starter-http/server"
    _ "go-spring.org/starter-ratelimit-redis"
    _ "go-spring.org/starter-redigo"
)

// The service label the handlers share; the rule in conf/ratelimit.properties is
// keyed by it, and it is the scope the budget is kept per.
const service = "ratelimit-redis:api"

func init() {
    // The Server bean named api (server.go) mounts the two replicas' routes.
    gs.Provide(func(runtime *outbound.Runtime) StarterHTTPServer.Server {
        return &apiServer{runtime}
    }).Name("api")
}

func executor(runtime *outbound.Runtime) chain.Executor {
    return runtime.ExecutorFor("ratelimit-redis", service, nil, resilience.TimeoutRetry{})
}

func serve(exec chain.Executor) http.HandlerFunc {
    return func(w http.ResponseWriter, r *http.Request) {
        op := chain.Operation{Request: chain.Request{Action: "serve"}}
        err := exec.Execute(r.Context(), op, new(chain.Recorder), func(context.Context, *chain.Round) error { return nil })
        switch {
        case err == nil:
            _, _ = w.Write([]byte("ok"))
        case errors.Is(err, chain.ErrRateLimited):
            http.Error(w, "429 Too Many Requests", http.StatusTooManyRequests)
        default:
            http.Error(w, "executor error: "+err.Error(), http.StatusInternalServerError)
        }
    }
}

func main() { smoke.Run(runTest) }
```

**server.go** — the net/http entry's `Server` bean mounting `/a/` and `/b`:

```go
type apiServer struct {
    runtime *outbound.Runtime
}

func (d *apiServer) Build(ctx context.Context, name string, config StarterHTTPServer.Config, runtime *inbound.Runtime) (*StarterHTTPServer.Instance, error) {
    s, err := StarterHTTPServer.NewInstance(config)
    if err != nil {
        return nil, err
    }
    out := d.runtime
    mux := s.ServeMux
    mux.Handle("/a/", serve(executor(out)))
    mux.Handle("/b/", serve(executor(out)))
    return s, nil
}
```

**source.go** — registers `conf/ratelimit.properties` as a file source for the rate-limit rules
root (`source.FileSource[resilience.RateLimitSettings]`, exported as both `source.Source` and
`gs.Runner`).

**conf/app.properties** — the complete, commented surface used above:

```properties
# The HTTP entry (starter-http/server); its Server bean named api mounts the routes.
spring.http.api.addr=127.0.0.1:9090

# --- redis client (owned by starter-redigo; the counters count through it) --
spring.redis.cache.backend=redigo
spring.redis.cache.addr=127.0.0.1:6379

# --- the starter's block -----------------------------------------------------
# client names the *gredis.Client bean that backs the shared counters (required).
spring.redis-ratelimit.client=cache
```

**conf/ratelimit.properties** — the budget itself, a governance rule (`RateLimitSettings`), not
starter config. This root has its own source, so keys are unprefixed:

```properties
# Both handlers declare action "serve", so they share one interface budget.
services[0].service=ratelimit-redis:api
services[0].rules[0].action.exact=serve
services[0].rules[0].limiter=redis:token-bucket
services[0].rules[0].rate-limit=2
services[0].rules[0].burst=5
```

**Verify** (with a local Redis, e.g. `examples/basic/docker-compose.yml`):

```bash
docker compose up -d
go run . &
for i in $(seq 1 10); do curl -s -o/dev/null -w '%{http_code}\n' localhost:9090/a/; done
# first 5 (burst) → 200, rest → 429; /b/ draws from the SAME budget
```

The runnable [examples/basic/](examples/basic/) asserts shared budget and refill (ten alternating
requests split exactly into 5×200 + 5×429, and after ~2.2s at least 2 tokens are granted again);
`examples/basic/check.sh` wraps it in docker compose.

---

## 2. Assembly & timing

### 2.1 Bean lifecycle

```
import starter-redigo + starter-ratelimit-redis
  └─ gs.Module(gs.OnProperty("spring.redis-ratelimit"))
        └─ conf.Bind(p, &c, "${spring.redis-ratelimit}") → Config{Client}
             ├─ Config.Client is required (value tag + expr); a boot error names it
             └─ r.Provide(func(client gs.Lazy[*gredis.Client]) *gredis.RateLimitProvider {
                    return gredis.NewRateLimitProvider(client)
                }, gs.TagArg(c.Client)).Name("redis").As[ratelimit.Provider]()

gs.Run()
  ├─ ratelimit.Factory collects every ratelimit.Provider bean and indexes by Algorithms()
  ├─ this starter's provider exports the `redis:token-bucket` algorithm
  ├─ the resilience manager uses the same Factory for its rate-limit stage
  ├─ bean wiring: the *gredis.Client named by client arrives as a gs.Lazy slot via
  │     TagArg(c.Client); Get() resolves it on each charge (the client's own governance
  │     needs this provider, so the lazy slot breaks the construction cycle)
  └─ on SIGTERM: nothing to release — the provider and limiters hold no connections,
                  limiter.Close is a no-op; the redis client's Close belongs to starter-redigo
```

### 2.2 One Execute call, layer by layer

`exec.Execute(ctx, op, rec, fn)` with the rule `limiter: redis:token-bucket, rate-limit: 2, burst: 5`:

1. The executor matches the operation identity (service/action), and takes/builds a `Limiter` for
   that rule through `ratelimit.Factory`. When a rule omits `limiter`, it defaults to
   `token-bucket` (the process-local algorithm); shared-store limiting requires
   `limiter: redis:token-bucket` explicitly.
2. The rate stage calls `Limiter.Allow(ctx, policy, 1)` (3 args) on every attempt. The `scope` is the
   **rule identity** (`ruleKey`): a service-scope rule uses the service label itself, while an action
   rule appends `#exact:<action>` or `#prefix:<prefix>`, so two rules of one service keep independent
   budgets. The first charge runs before the breaker gate (a limited call never spends a half-open
   trial permit), and every retry is charged again.
3. Zero `RateLimit` short-circuits to an unlimited pass-through with **no Redis round-trip**. A lost
   rule therefore means no limiting at all: that is a governance-config symptom, not a store one.
4. Denials have a 10ms in-memory cache: while the latest denial is warm, no Redis call is made;
   grants (which spend budget) always go to Redis.
5. The atomic Lua script runs inside Redis on key `ratelimit:<scope>` (hash of `tokens` + `ts`),
   EVALSHA first with an EVAL fallback on NOSCRIPT (which teaches the server the script): refill by
   `elapsed × rate` capped at `burst`, consume if enough, `HSET` the new state, `EXPIRE` the key to
   `ceil(burst/rate)+1` seconds (idle keys self-delete).
6. The script answers 1 or 0. Because the state lives in Redis, every replica drawing on the same
   key shares one budget — the whole point of this starter.
7. A 0 comes back as `chain.ErrRateLimited`; the caller answers 429 (the example and gateway do).
8. `Burst <= 0` defaults to `max(1, int(RateLimit))` inside the store.
9. Counter-store traffic rides the client's full governed path (timeout, breaker, span, the lot); the
   executor marks the ctx around its store call so a charge skips its own rate stage and the store
   never limits itself.
10. Redis failure is fail-open by default: `Allow` errors, the executor logs a Warn and lets the
    call through; setting the rule's `deny-on-failure=true` flips it to fail-closed (the call fails
    with an error wrapping the store error).

### 2.3 What the store does NOT do

- It does not implement sliding/fixed windows: the provider exports only `redis:token-bucket`, so
  any other algorithm name is refused when the document is applied (Factory/`New`), rather than
  silently counted as a bucket. The atomic script is what makes a shared budget correct, and a
  window does not map onto one script cheaply.
- It does not queue or support warm-up: `Provider.Validate` rejects `max-wait > 0` and
  `warm-up > 0` when the document is applied, and an over-limit unit is rejected immediately.
  Waiting for a token would mean polling Redis; keep queueing for the in-memory store.
- It keeps no metrics of its own — a rate-limited call shows up as
  `resilience.error_type=rate_limited` on the executor's observe layer.
- It does not adjudicate: rejecting over-limit calls and choosing open-vs-closed on a counter error
  are the executor's decisions.

---

## 3. Configuration reference

All keys live under `spring.redis-ratelimit` (exact-match, no relaxed forms). The
block's presence is what arms the starter; no other key belongs under it.

| Key | Type | Default | Behavior / interactions | Misconfiguration consequence |
|-----|------|---------|-------------------------|------------------------------|
| `client` | string | — | **Required.** Name of the `*gredis.Client` bean under `spring.redis.<client>`; checked at bind time with `expr:"$ != ''"`, and injected at bean registration as the `gs.Lazy[*gredis.Client]` named by `TagArg(c.Client)`. | Empty → boot fails naming `Config.Client`; a name with no such bean → bean-wiring failure at boot. |

⚠ The rate-limit knobs (`rate-limit`, `burst`, `limiter`, `window`, `max-wait`, `warm-up`,
`cold-factor`, `deny-on-failure`) are NOT starter config: they are `ratelimit.Policy` fields on
the governance rule document, per service.

---

## 4. Verification & fault drills

### 4.1 Shared budget across "replicas"

```bash
for i in $(seq 1 10); do
  p=/a/; [ $((i%2)) -eq 1 ] || p=/b/
  curl -s -o/dev/null -w "%{http_code} " localhost:9090$p
done; echo   # exactly burst 200s interleaved across /a/ and /b/, rest 429
```

State in Redis (the rule is `action.exact=serve`, so its scope is
`ratelimit-redis:api#exact:serve`; a service-scope rule `action.exact=-` uses the bare service
label):

```bash
redis-cli hgetall 'ratelimit:ratelimit-redis:api#exact:serve'   # tokens + ts
redis-cli ttl 'ratelimit:ratelimit-redis:api#exact:serve'       # ceil(burst/rate)+1
```

### 4.2 Burst + refill drill

With `rate-limit: 2, burst: 5`: drain the budget (5×200), then wait ~2.2s and confirm continuous
refill (`curl` loop → at least `rate × seconds` new 200s). The examples/basic/ automates exactly this.

### 4.3 Redis outage drill

Stop Redis (`docker compose stop redis`): every `Allow` errors; by default the executor allows the
call, so the endpoints keep answering 200 — a broken counter backend means no limiting, not an
outage (with `deny-on-failure=true` the call fails instead). Fix Redis to restore enforcement.

### 4.4 Through starter-gateway

Nothing per route: with this starter configured, a route's budget is already shared by every gateway
replica, and the filter takes the budget only.

```properties
spring.gateway.routes.api.filters=rateLimit(rate=100)
```

### 4.5 Smoke test

```bash
cd examples/basic/ && ./check.sh    # docker-gated: compose up redis, run self-asserting examples/basic/
```

---

## 5. Troubleshooting

| Symptom | Likely cause | Fix |
|---------|--------------|-----|
| Boot fails naming `Config.Client` / `spring.redis-ratelimit.client` | the block is present but `client` is empty or missing | Set it to an existing `spring.redis.<name>`. |
| Boot fails while wiring the store (no bean named `<x>` of type `*gredis.Client`) | `client` names a redis instance that is not configured | Add `spring.redis.<x>` (or fix the name). |
| Different replicas limit independently | no store is contributed (each executor kept its private budget), replicas point at different Redis instances, or the rule omits `limiter: redis:token-bucket` (so it uses the local algorithm) | Configure this starter on every replica, point them at one Redis, and name `redis:token-bucket` in the rule. |
| No limiting at all, everything 200 | the service's policy has `rate-limit: 0`, or Redis is unreachable (fail-open by default) | Set an explicit positive `rate-limit` in the rules file; check Redis. |
| The document is rejected with unknown algorithm / does not support algorithm | the rule asks for `limiter: sliding-window` or another algorithm this store does not export | Model the cap as `rate-limit`/`burst` with `redis:token-bucket`, or keep window algorithms on the in-memory store. |
| The document is rejected for queueing or warm-up | the rule sets `max-wait > 0` or `warm-up > 0`, which `Provider.Validate` rejects at apply time | Drop those knobs (keep queueing/warm-up on the in-memory store). |
| An app whose document configures no rate limit has no limiting | with no matching rule, every executor is a pass-through | Give the label a rule with a positive `rate-limit`; this starter only moves the counters. |

---

## 6. Design Health

| Metric | Value |
|--------|-------|
| Config keys | 1 |
| Required | 1 (`client`) |
| Quickstart external deps | 1 (Redis) |
| "Watch out" entries | 3 (token-bucket only, no queueing/warm-up, fail-open by default) |

Design notes:

- `ratelimit.Factory` collects every `Provider` bean by algorithm name; one algorithm exported by
  two providers is a wiring error. There is at most one counter store, collected by the container;
  no per-route or per-store registry exists.
- The provider holds no upstream SDK client directly: it resolves the family client through
  `gs.Lazy[*gredis.Client]` and charges it over the client's full governed path (the lazy slot breaks
  the construction cycle).
- The store's boundaries (token-bucket only, no queueing/warm-up, fail-open by default with
  fail-closed opt-in) are deliberate: the atomic script is what makes a shared budget correct.
