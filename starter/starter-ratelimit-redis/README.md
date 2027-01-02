# starter-ratelimit-redis

Redis-backed counters for Go-Spring's rate-limit stage: it contributes a
[`ratelimit.Provider`](../../cloud/governance/capability/ratelimit/factory.go) store whose token
buckets live in Redis, so every replica of a service spends one budget per scope instead of each
replica counting its own.

## What it does

- Contributes exactly one `ratelimit.Provider` bean named `redis` (concrete type
  `*gredis.RateLimitProvider`, registered via `.As[ratelimit.Provider]()`), exporting the algorithm
  `redis:token-bucket` over the `*gredis.Client` bean named by
  [`spring.redis-ratelimit.client`](#configuration).
- A rule selects the store by naming its algorithm, `limiter: redis:token-bucket`. With no provider
  exporting that name the document is refused at apply time; contributing this one makes the name
  available, and every executor that resolves the rule charges the shared store. The counter is
  shared, the executor is not — each service label has its own executor — and what a shared store
  widens is only how far a budget reaches, never what it covers.
- The counting itself (atomic refill + consume in one Lua `EVAL`/`EVALSHA`, bucket state in a hash, key TTL
  against cold-key pileup, a 10ms in-memory cache for denials to absorb storms) is the implementation in
  `cloud/redis`; this starter only decides where the counters live.
- The executor/breaker/retry logic is untouched: rejecting or queueing over-limit calls stays the
  executor's job. Cross-replica limiting is therefore "run this starter and name
  `redis:token-bucket` in the rule", with nothing per route and nothing per client to switch.

## Configuration

```properties
# The redis client (starter-redigo)
spring.redis.cache.backend=redigo
spring.redis.cache.addr=127.0.0.1:6379

# Names the *gredis.Client bean that backs the shared counters. Required —
# an empty value fails wiring.
spring.redis-ratelimit.client=cache
```

The block's presence is what turns the starter on; an imported but unconfigured starter contributes
nothing and each executor keeps counting in a private budget of its own. The rate-limit knobs
(`rate-limit`, `burst`, `limiter`, `window`, `max-wait`, `warm-up`, `cold-factor`,
`deny-on-failure`) are
[`ratelimit.Policy`](../../cloud/governance/capability/ratelimit/policy.go)
fields on the governance rule document, not starter configuration.

## Consuming it

Nothing is wired per call site: whatever already limits — a client starter's executor, the gateway's
`rateLimit` filter — spends this store once the starter is configured.

```properties
# The filter takes the budget, not a store: with this starter running, the
# budget is shared by every gateway replica.
spring.gateway.routes.api.filters=rateLimit(rate=100)
```

Application code that builds its own policy goes through the same authority:

```go
exec := runtime.ExecutorFor("ratelimit-redis", "ratelimit-redis:api", nil, resilience.TimeoutRetry{})
op := chain.Operation{Request: chain.Request{Action: "serve"}}
err := exec.Execute(ctx, op, new(chain.Recorder), func(context.Context, *chain.Round) error { return nil })
// errors.Is(err, chain.ErrRateLimited) → 429
```

## Limits

- It supports token buckets only. The provider exports only `redis:token-bucket` through
  `ratelimit.Provider.Algorithms()`, so any other algorithm name (for example `sliding-window`,
  `fixed-window`) is refused when the document is applied instead of being counted as a bucket. The
  atomic script is what makes a shared budget correct, and a window does not map onto one script
  cheaply.
- Queueing and warm-up are not offered: `Provider.Validate` rejects `max-wait > 0` and
  `warm-up > 0` when the document is applied, and an over-limit call is rejected immediately with
  `chain.ErrRateLimited`. Waiting for a token would mean polling Redis; keep queueing for the
  in-memory store.
- A Redis outage does not stop calls by default: the executor logs the failing counter store (Warn)
  and lets the call through; set the rule's `deny-on-failure=true` to fail the call instead
  (fail-closed).
- Clock: refill math runs inside Redis with the caller-supplied `now` (millisecond precision), so
  replica clock skew directly affects fairness.

## Testing

`go test ./...` is pure unit coverage: the wiring contract (a configured starter contributes the
`ratelimit.Provider` bean named `redis` exporting the algorithm `redis:token-bucket`, an unconfigured one
contributes none, an empty client name fails startup, and the lazy client slot breaks the construction
cycle with the redis client starter), and — in `cloud/redis` — what the store sends (EVALSHA for the
`ratelimit:<scope>` key with the policy's rate/burst/requested tokens, the EVAL fallback on
NOSCRIPT, the no-Redis pass-through for an empty budget, the in-memory denial cache, and the store not
limiting itself). What only Redis can answer — shared budgets across replicas, atomic batches, TTL
expiry, grants under concurrency — is asserted by [examples/basic/](examples/basic/), whose docker-gated
`check.sh` runs two "replicas" against a real Redis and self-asserts the budget and its refill.

## Design Notes

* **It plugs the counters seam, not the execution-engine seam.** The rate-limit stage lets a
  `ratelimit.Provider` contribute algorithms/stores, and `ratelimit.Factory` collects every provider
  by algorithm name; this starter supplies only the shared-store provider and leaves the executor's
  breaker/retry/timeout logic untouched.
* **The counting logic is not implemented here.** The atomic Lua token bucket lives in
  `cloud/redis`; this starter only decides where the counters live, and any family client bean
  published by a redis starter can back it. Counter traffic rides the client's full governed path and
  skips its own rate stage via a context mark.
* **Keys live at `ratelimit:<scope>` in one Redis.** Independent scopes are independent budgets, so
  the scope name is the isolation mechanism.
