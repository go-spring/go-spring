/*
 * Copyright 2025 The Go-Spring Authors.
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *      https://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

package StarterGovernanceSentinel

import (
	"context"
	"testing"
	"time"

	"go-spring.org/cloud/governance/capability/matcher"
	"go-spring.org/cloud/governance/capability/ratelimit"
	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/testing/assert"
)

// TestProviderIsSelectableAlgorithm proves the fusion: a resilience policy that
// names `sentinel:flow` as its limiter runs sentinel's flow control inside the SAME
// pipeline — matching, timeout, retry and the neutral rejection are still the
// engine's, not a second executor's.
func TestProviderIsSelectableAlgorithm(t *testing.T) {
	fact, err := ratelimit.NewFactory([]ratelimit.Provider{
		ratelimit.NewLocalProvider(),
		Provider{},
	})
	assert.Error(t, err).Nil()

	mgr, err := resilience.NewManager(fact)
	assert.That(t, err).Nil()
	apply := func(rate float64) {
		t.Helper()
		assert.Error(t, mgr.ApplyRateLimit(resilience.RateLimitSettings{
			Services: []resilience.RateLimitService{{
				Service: "svc-fusion",
				Rules: []resilience.RateLimitRule{{
					ActionMatch: matcher.ActionMatch{Exact: matcher.ServiceScopeAction},
					Policy:      ratelimit.Policy{Limiter: LimiterAlgorithm, RateLimit: rate},
				}},
			}},
		})).Nil()
	}
	apply(1)

	exec := mgr.Wrap("svc-fusion", nil, resilience.TimeoutRetry{})
	run := func() error {
		return exec.Execute(context.Background(), chain.Operation{Service: "svc-fusion"}, new(chain.Recorder),
			func(context.Context, *chain.Round) error { return nil })
	}

	assert.Error(t, run()).Nil()
	assert.Error(t, run()).Is(chain.ErrRateLimited)

	// A pushed policy is a rule swap on the same counter: the next call sees the
	// new rate and the engine's neutral rejection still carries the verdict.
	apply(1000)
	assert.Error(t, run()).Nil()
}

// factoryProbe makes gs build the factory so the test can inspect it.
type factoryProbe struct{}

// TestProviderIsRegisteredInTheContainer pins the import-time contribution: the
// process limiter factory indexes "sentinel:flow" once this package is linked.
func TestProviderIsRegisteredInTheContainer(t *testing.T) {
	var f *ratelimit.Factory

	gs.Web(false).Configure(func(app gs.App) {
		app.Provide(func(fact *ratelimit.Factory) *factoryProbe {
			f = fact
			return &factoryProbe{}
		}).Export(gs.As[gs.Rooter]())
	}).RunTest(t, func(_ *struct{}) {
		if f == nil {
			t.Fatal("the limiter factory bean was not injected")
		}
		if _, err := f.NewLimiter(LimiterAlgorithm, "svc"); err != nil {
			t.Fatalf("the sentinel algorithm must be registered: %v", err)
		}
	})
}

// TestGeometryKeepsSubUnitRateAdmissible pins the unit normalization that is
// easy to miss: sentinel's reject check is `count + n > threshold`, so a
// threshold below one unit admits nothing. A rate under one per second
// stretches the interval until it holds a whole unit instead of rejecting
// every call.
func TestGeometryKeepsSubUnitRateAdmissible(t *testing.T) {
	g := geometryFor(ratelimit.Policy{RateLimit: 0.5})
	assert.That(t, g.statMs).Equal(uint32(2000))
	assert.That(t, g.threshold).Equal(1.0)

	// An explicit window still wins when it already holds one unit.
	g = geometryFor(ratelimit.Policy{RateLimit: 0.5, Window: 10 * time.Second})
	assert.That(t, g.statMs).Equal(uint32(10000))
	assert.That(t, g.threshold).Equal(5.0)
}

// TestGeometryWarmUpStaysPerSecond pins warm-up's unit: sentinel's warm-up
// calculator fills one token per 1/Threshold second and reads pass-QPS, so the
// interval must stay one second and the threshold IS the rate. Window and
// MaxWait are dropped — the ramp bounds admission on its own.
func TestGeometryWarmUpStaysPerSecond(t *testing.T) {
	p := ratelimit.Policy{
		RateLimit: 10, Window: 5 * time.Second,
		MaxWait: 100 * time.Millisecond, WarmUp: 30 * time.Second, ColdFactor: 3,
	}
	g := geometryFor(p)
	assert.That(t, g.statMs).Equal(uint32(1000))
	assert.That(t, g.threshold).Equal(10.0)
	assert.That(t, g.queue).False()

	rule := flowRule("svc", p, g)
	assert.That(t, rule.StatIntervalInMs).Equal(uint32(1000))
	assert.That(t, rule.Threshold).Equal(10.0)
	assert.That(t, rule.WarmUpPeriodSec).Equal(uint32(30))
	assert.That(t, rule.MaxQueueingTimeMs).Equal(uint32(0))
}

// TestGeometryKeepsFractionalRate pins the flooring trap: sentinel counts whole
// charges, so a fractional threshold silently loses its fraction. The interval
// is grown until it holds a whole number of charges, keeping the pace exact.
func TestGeometryKeepsFractionalRate(t *testing.T) {
	cases := []struct {
		rate      float64
		wantStat  uint32
		wantWhole int
	}{
		{1.5, 1334, 2},   // 2 charges / 1.334s = 1.499/s
		{2.5, 1200, 3},   // 3 charges / 1.2s   = 2.5/s
		{10.5, 1048, 11}, // 11 charges / 1.048s = 10.496/s
	}
	for _, c := range cases {
		g := geometryFor(ratelimit.Policy{RateLimit: c.rate})
		assert.That(t, g.statMs).Equal(c.wantStat)
		assert.That(t, int(g.threshold)).Equal(c.wantWhole)
		realized := float64(c.wantWhole) / (float64(c.wantStat) / 1000)
		if realized < c.rate*0.99 {
			t.Fatalf("rate %v realized as %v", c.rate, realized)
		}
	}
}

// TestFractionalRateAdmitsTheWholeCharges proves the fix on the live rule:
// 1.5/s admits two charges at once, not one.
func TestFractionalRateAdmitsTheWholeCharges(t *testing.T) {
	l, err := Provider{}.New(LimiterAlgorithm, "test-fractional")
	assert.Error(t, err).Nil()
	pol := ratelimit.Policy{Limiter: LimiterAlgorithm, RateLimit: 1.5}

	for i := 0; i < 2; i++ {
		ok, err := l.Allow(context.Background(), pol, 1)
		assert.Error(t, err).Nil()
		assert.That(t, ok).True()
	}
	ok, err := l.Allow(context.Background(), pol, 1)
	assert.Error(t, err).Nil()
	assert.That(t, ok).False()
}

func TestValidateRefusesWarmUpBelowOnePerSecond(t *testing.T) {
	p := Provider{}
	assert.Error(t, p.Validate(LimiterAlgorithm, ratelimit.Policy{RateLimit: 0.5, WarmUp: time.Second})).NotNil()
	assert.Error(t, p.Validate(LimiterAlgorithm, ratelimit.Policy{RateLimit: 1, WarmUp: time.Second})).Nil()
	assert.Error(t, p.Validate(LimiterAlgorithm, ratelimit.Policy{RateLimit: 0.5})).Nil()
}

// TestSubUnitRateAdmitsOnePerStretchedInterval proves the normalization on the
// live rule: half a request per second admits one call, then refuses the next
// until the stretched interval rolls.
func TestSubUnitRateAdmitsOnePerStretchedInterval(t *testing.T) {
	l, err := Provider{}.New(LimiterAlgorithm, "test-sub-unit")
	assert.Error(t, err).Nil()
	pol := ratelimit.Policy{Limiter: LimiterAlgorithm, RateLimit: 0.5}

	ok, err := l.Allow(context.Background(), pol, 1)
	assert.Error(t, err).Nil()
	assert.That(t, ok).True()
	ok, err = l.Allow(context.Background(), pol, 1)
	assert.Error(t, err).Nil()
	assert.That(t, ok).False()
}

// TestMaxWaitQueuesThenAdmits proves a positive MaxWait shapes the burst into a
// wait at the configured pace instead of an outright rejection.
func TestMaxWaitQueuesThenAdmits(t *testing.T) {
	l, err := Provider{}.New(LimiterAlgorithm, "test-queue-then-admit")
	assert.Error(t, err).Nil()
	pol := ratelimit.Policy{Limiter: LimiterAlgorithm, RateLimit: 20, MaxWait: time.Second}

	start := time.Now()
	for i := 0; i < 3; i++ {
		ok, err := l.Allow(context.Background(), pol, 1)
		assert.Error(t, err).Nil()
		assert.That(t, ok).True()
	}
	// Three charges at 20/s cannot all land at once: 50ms of pacing separates
	// them, so two slots (100ms) must have passed.
	assert.That(t, time.Since(start) >= 80*time.Millisecond).True()
}

// TestMaxWaitHonorsCtx pins the contract sentinel's own queueing cannot keep:
// a wait ends when the caller's ctx does, not only when the queue budget runs
// out.
func TestMaxWaitHonorsCtx(t *testing.T) {
	l, err := Provider{}.New(LimiterAlgorithm, "test-queue-ctx")
	assert.Error(t, err).Nil()
	pol := ratelimit.Policy{Limiter: LimiterAlgorithm, RateLimit: 2, MaxWait: 5 * time.Second}

	ok, err := l.Allow(context.Background(), pol, 1) // fills the first slot
	assert.Error(t, err).Nil()
	assert.That(t, ok).True()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	start := time.Now()
	ok, err = l.Allow(ctx, pol, 1)
	assert.Error(t, err).Nil()
	assert.That(t, ok).False()
	assert.That(t, time.Since(start) < time.Second).True()
}

// TestCloseRetiresTheBudget proves a dropped counter releases sentinel's
// process-global state: after Close the resource has no rule, so the call is
// admitted, and a fresh policy loads cleanly on the same resource.
func TestCloseRetiresTheBudget(t *testing.T) {
	ctx := context.Background()
	l, err := Provider{}.New(LimiterAlgorithm, "test-close")
	assert.Error(t, err).Nil()
	pol := ratelimit.Policy{Limiter: LimiterAlgorithm, RateLimit: 1}

	ok, err := l.Allow(ctx, pol, 1)
	assert.Error(t, err).Nil()
	assert.That(t, ok).True()
	ok, err = l.Allow(ctx, pol, 1)
	assert.Error(t, err).Nil()
	assert.That(t, ok).False() // the budget is spent

	assert.Error(t, l.Close()).Nil()
	ok, err = l.Allow(ctx, pol, 1)
	assert.Error(t, err).Nil()
	assert.That(t, ok).True() // a retired budget admits

	// The resource's rule is gone, so a counter created on the same scope
	// serves its own budget without inheriting the retired one's refusal.
	again, err := Provider{}.New(LimiterAlgorithm, "test-close")
	assert.Error(t, err).Nil()
	ok, err = again.Allow(ctx, ratelimit.Policy{Limiter: LimiterAlgorithm, RateLimit: 1000}, 1)
	assert.Error(t, err).Nil()
	assert.That(t, ok).True()
}
