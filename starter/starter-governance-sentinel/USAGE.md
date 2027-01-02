# Usage — starter-governance-sentinel

This module makes sentinel-golang a **rate-limit algorithm** of the outbound
resilience engine. It is not a backend selection and not a second executor.

## 1. Import

```go
import _ "go-spring.org/starter-governance-sentinel"
```

At import the module:

- calls `sentinel.InitDefault()` — a broken environment panics on boot;
- registers a `ratelimit.Provider` exporting the algorithm name `sentinel:flow`.

## 2. Select the algorithm

In the governance document (hot-reloadable):

```properties
spring.governance.rate-limit.services[0].service=orders
spring.governance.rate-limit.services[0].rules[0].action=-
spring.governance.rate-limit.services[0].rules[0].limiter=sentinel:flow
spring.governance.rate-limit.services[0].rules[0].rate-limit=100
spring.governance.rate-limit.services[0].rules[0].window=1s
```

`limiter` is the algorithm name. Any provider in the process can export it;
`sentinel:flow` is the one this module adds. Choosing it changes only the flow
decision — the engine still applies timeout, retry, breaker and matching.

Programmatically:

```go
fact, _ := ratelimit.NewFactory([]ratelimit.Provider{
	ratelimit.NewLocalProvider(),
	StarterGovernanceSentinel.Provider{},
})
mgr := resilience.NewManager(fact)
mgr.ApplyRateLimit(resilience.RateLimitSettings{Services: []resilience.RateLimitService{{
	Service: "orders",
	Rules: []resilience.RateLimitRule{{
		ActionMatch: matcher.ActionMatch{Exact: matcher.ServiceScopeAction},
		Policy: ratelimit.Policy{
			Limiter:   StarterGovernanceSentinel.LimiterAlgorithm,
			RateLimit: 100,
		},
	}},
}}})
exec := mgr.Wrap("orders", nil, resilience.TimeoutRetry{})
```

## 3. What maps

| Neutral knob | Sentinel rule field |
| --- | --- |
| `RateLimit` | `Threshold` (per second, normalized to `StatIntervalInMs`) |
| `Window` | `StatIntervalInMs`; stretched when needed so the interval holds a whole number of charges (sentinel floors a fractional threshold) |
| `MaxWait` | `ControlBehavior = Throttling` with a zero queueing budget; the wait is taken by the limiter so ctx ends it |
| `WarmUp` / `ColdFactor` | `TokenCalculateStrategy = WarmUp` (+ period / cold factor), always at a one-second interval |

Warm-up wins over queueing: sentinel pairs WarmUp only with Reject. It also
ignores `Window` (its ramp is per second), and a warm-up policy with
`RateLimit < 1` per second is refused when the document is applied — sentinel
cannot admit a fraction of a charge. A fractional warm-up rate is floored
(`10.5/s` serves `10/s`).

Not mapped (and not faked): `Burst` (sentinel has no burst), the local
algorithm kind (this provider IS the algorithm), and every non-flow stage
(timeout / retry / breaker / matching belong to the engine).

## 4. Troubleshooting

**`ratelimit: unknown algorithm "sentinel:flow"`** — the module is not linked. The
provider is registered by the sentinel starter's `init`; a blank import (or an
import of a package that links it) is required.

**`panic: starter-governance-sentinel: sentinel init failed`** — sentinel's own
environment is broken (typically a bad `SENTINEL_*` setting). Fix the
environment; the framework refuses to boot with a half-initialized SDK.

**The limit looks shared across two rules of one service** — the engine scopes a
counter by rule identity, not by service alone. Give each rule its own `action`
(or work on the default rule, whose scope IS the service).

**`Burst` has no effect** — expected: sentinel's flow rule has no burst term.
Use `RateLimit` + `Window` (and `MaxWait` for queueing).

**`sentinel: flow: warm-up requires rate-limit >= 1 per second`**
— sentinel's warm-up is a per-second ramp and cannot admit a fraction of a
charge. Raise the rate or drop the warm-up; the document is refused at apply
time, so the previous policy keeps serving.

**A queued call returns when the caller's deadline does** — expected:
`MaxWait` is enforced by the limiter, not by sentinel's own queueing, so a
caller context always bounds the wait.

## 5. Tests

- `limiter_test.go` drives the provider end to end through the resilience
  engine: a policy naming `sentinel:flow` admits its budget then returns the engine's
  neutral `ErrRateLimited`.
- The container test proves the import-time registration reaches the process
  limiter factory.
