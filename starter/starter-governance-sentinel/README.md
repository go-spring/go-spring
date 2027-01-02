# starter-governance-sentinel

[English](README.md) | [中文](README_CN.md)

`starter-governance-sentinel` lets [alibaba/sentinel-golang][sentinel] answer the
**rate-limit decision** of the outbound resilience engine.

It contributes a `ratelimit.Provider` bean exporting the algorithm name
`sentinel:flow`. A governance policy selects it with `limiter: sentinel:flow`, exactly
like the bundled `token-bucket`; the resilience engine keeps ownership of
timeout, retry, circuit breaking, rule matching, per-rule keys and metrics, so
there is no second executor and no duplicated pipeline.

[sentinel]: https://github.com/alibaba/sentinel-golang

## Installation

```bash
go get go-spring.org/starter-governance-sentinel
```

## Quick Start

```go
import _ "go-spring.org/starter-governance-sentinel"
```

Importing the module calls `sentinel.InitDefault()` (panicking on failure) and
registers the provider with the process limiter factory.

Select it from the governance document:

```properties
# governance document
spring.governance.rate-limit.services[0].service=orders
spring.governance.rate-limit.services[0].rules[0].limiter=sentinel:flow
spring.governance.rate-limit.services[0].rules[0].rate-limit=100
```

Or programmatically:

```go
import (
	"go-spring.org/cloud/governance/capability/matcher"
	"go-spring.org/cloud/governance/capability/ratelimit"
	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
	"go-spring.org/starter-governance-sentinel"
)

fact, _ := ratelimit.NewFactory([]ratelimit.Provider{
	ratelimit.NewLocalProvider(),
	StarterGovernanceSentinel.Provider{},
})
mgr := resilience.NewManager(fact)
_ = mgr.ApplyRateLimit(resilience.RateLimitSettings{Services: []resilience.RateLimitService{{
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

prop := traffic.NewDefaultPropagator(traffic.DefaultBinding())
client := &http.Client{Transport: resilience.NewRoundTripper(http.DefaultTransport, exec, "orders", prop, nil)}
```

An algorithm name no provider exports is rejected when the document is applied,
so a typo fails at the source boundary rather than at the first call.

## Policy mapping

| Neutral knob | Sentinel flow rule |
| --- | --- |
| `RateLimit` + `Window` | `Threshold` per `StatIntervalInMs` (normalized: per-second → per-window). Sentinel counts whole charges, so the interval is stretched until it holds an integer number of them: `0.5/s` becomes one charge per 2s, `1.5/s` two per 1.334s. The requested window is a floor and may grow. |
| `MaxWait` | `Throttling` with an empty queueing budget; the wait itself is taken by the limiter, so it ends when the caller's ctx does (sentinel's own queueing sleep is not cancellable). |
| `WarmUp` / `ColdFactor` | `WarmUp` token strategy at a fixed one-second interval; warm-up wins over queueing (sentinel pairs WarmUp with Reject only). |

Warm-up is a per-second ramp in sentinel: its threshold IS the rate and its
statistic interval must stay one second, so `Window` and `MaxWait` are ignored
while `WarmUp` is set, and a warm-up policy with `RateLimit < 1` per second is
refused when the document is applied (the backend cannot serve it). Because
sentinel counts whole charges, a fractional warm-up rate is floored (`10.5/s`
serves `10/s`).

Two accuracy limits are sentinel's own: an interval that cannot reuse its
global statistic falls back to a tumbling bucket (a bucket boundary may pass up
to twice the threshold), and the warm-up ramp is not smoothed across that
boundary.

Knobs a limiter legitimately cannot map are not faked: `Burst` has no sentinel
counterpart, and the rule's algorithm kind is `sentinel:flow` rather than
`token-bucket`.

## Boundaries

- **Rate limiting only.** Timeout, retry, the circuit breaker, per-call rule
  matching (service/action/metadata) and the metrics/state plane all stay in the
  resilience engine.
- **No global selection.** The provider is selected per rule by algorithm name;
  there is no `spring.resilience.driver` key and no backend bean.
- **Per-rule budgets.** The engine passes the rule identity as the counter
  scope, so two rules of one service keep independent budgets (the default
  rule's scope is the service label).
- **Released with the counter.** Sentinel keys rules and statistics globally by
  resource name, so the provider drops a resource's rule when the counter that
  owned it is closed — a rule that left the document or a changed algorithm
  kind does not leave state behind.
- **Sentinel v1.0.4 pin.** Later minors reshuffled rule struct fields; the pin
  keeps the translation stable.

See [`examples/basic/`](examples/basic/) for a self-contained smoke (no docker required).
