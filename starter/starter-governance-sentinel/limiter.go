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

// limiter.go contributes sentinel-golang as a RATE-LIMIT ALGORITHM, not as a
// second executor. It implements [ratelimit.Provider], so a policy selects it
// exactly like the bundled token bucket (`limiter: sentinel:flow`) while the
// resilience pipeline keeps ownership of timeout, retry, rule matching,
// per-rule keys and metrics.
//
// This file also holds the ONE translation from the neutral policy onto
// sentinel's flow rule. Timeout, retry, breaker and matching belong to the
// resilience engine and are not translated here.

package StarterGovernanceSentinel

import (
	"context"
	"fmt"
	"math"
	"sync"
	"time"

	sentinel "github.com/alibaba/sentinel-golang/api"
	"github.com/alibaba/sentinel-golang/core/base"
	"github.com/alibaba/sentinel-golang/core/flow"
	"go-spring.org/cloud/governance/capability/ratelimit"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/timeutil"
)

// LimiterAlgorithm is the algorithm name a rule writes to run its rate limit on
// sentinel's flow control: `limiter: sentinel:flow`. The name follows the
// provider:algorithm convention (`redis:token-bucket`), so a rule says both
// whose counter it uses and which algorithm it is.
const LimiterAlgorithm = "sentinel:flow"

// Provider exports the sentinel-backed limiter algorithm to the process's
// [ratelimit.Factory]. Contribute it as a [ratelimit.Provider] bean (the
// starter does this on import); the factory rejects a rule naming an algorithm
// no provider exports.
type Provider struct{}

var _ ratelimit.Provider = Provider{}

// Algorithms reports the one algorithm this provider answers.
func (Provider) Algorithms() []string { return []string{LimiterAlgorithm} }

// Validate pins the one combination sentinel cannot serve. Warm-up is a
// per-second ramp in sentinel — its calculator fills one token per
// 1/Threshold second and reads pass-QPS — so the statistic interval must stay
// one second and the threshold IS the rate. A rate below one per second then
// cannot admit even a single charge, and no interval scaling rescues it, so
// the policy is refused at document-apply time instead of silently rejecting
// every call.
func (Provider) Validate(_ string, p ratelimit.Policy) error {
	if p.WarmUp > 0 && p.RateLimit < 1 {
		return fmt.Errorf(
			"sentinel: flow: rate-limit-warm-up-duration requires rate-limit >= 1 per second, got %v",
			p.RateLimit)
	}
	return nil
}

// New binds a flow counter to scope — the rule's identity key, so two rules of
// one service get independent budgets. The counter holds no state of its own:
// sentinel keys everything by resource name. The algorithm is not re-checked
// here: the factory only calls New with a name this provider exported through
// [Provider.Algorithms].
func (Provider) New(_ string, scope string) (ratelimit.Limiter, error) {
	return &flowLimiter{resource: scope}, nil
}

// flowLimiter charges one scope's budget in sentinel. The neutral policy
// travels with every call, so a rule change is a rule swap on the resource, not
// a new counter — the accumulated statistic survives a numeric change.
type flowLimiter struct {
	resource string

	mu     sync.Mutex
	policy ratelimit.Policy
	geom   geometry
	loaded bool
	closed bool
}

func (l *flowLimiter) Allow(ctx context.Context, p ratelimit.Policy, n int) (bool, error) {
	if p.RateLimit <= 0 || n <= 0 {
		l.clear()
		return true, nil
	}
	g, closed, err := l.load(p)
	if err != nil {
		return false, err
	}
	if closed {
		// Close retired this budget while the call was in flight; the limit it
		// enforced no longer exists (see [ratelimit.Limiter.Close]).
		return true, nil
	}
	if !g.queue {
		return l.check(n)
	}
	// A queued charge: sentinel decides whether this instant has a turn
	// (Throttling with an empty queueing budget), and the wait is taken here,
	// where both the ctx and rate-limit-max-wait bound it. Sentinel's own
	// queueing sleeps inside Entry, where neither can reach it.
	deadline := time.Now().Add(p.MaxWait)
	for {
		admitted, err := l.check(n)
		if admitted || err != nil {
			return admitted, err
		}
		remain := time.Until(deadline)
		if remain <= 0 {
			return false, nil
		}
		wait := g.spacingFor(n)
		if wait > remain {
			wait = remain
		}
		if !timeutil.Sleep(ctx, wait) {
			return false, nil
		}
	}
}

// check asks sentinel for one verdict on the loaded rule.
func (l *flowLimiter) check(n int) (bool, error) {
	entry, blockErr := sentinel.Entry(l.resource,
		sentinel.WithBatchCount(uint32(n)),
		sentinel.WithTrafficType(base.Outbound))
	if blockErr != nil {
		// Budget exhausted (or the turn has not come): a verdict, not a store
		// failure.
		return false, nil
	}
	entry.Exit()
	return true, nil
}

// load materializes the rule a changed policy asks for and returns the geometry
// the call runs under. The second result reports a retired budget.
func (l *flowLimiter) load(p ratelimit.Policy) (geometry, bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return geometry{}, true, nil
	}
	if l.loaded && l.policy == p {
		return l.geom, false, nil
	}
	g := geometryFor(p)
	if _, err := flow.LoadRulesOfResource(l.resource, []*flow.Rule{flowRule(l.resource, p, g)}); err != nil {
		return geometry{}, false, errutil.Explain(err, "sentinel: flow rule for %q", l.resource)
	}
	l.policy, l.geom, l.loaded = p, g, true
	return g, false, nil
}

// clear retires the resource's rule without closing the counter: a policy whose
// RateLimit dropped to zero disables the stage, and a later positive rate turns
// it back on.
func (l *flowLimiter) clear() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.loaded {
		return
	}
	_, _ = flow.LoadRulesOfResource(l.resource, nil)
	l.policy, l.geom, l.loaded = ratelimit.Policy{}, geometry{}, false
}

// Close retires the budget and drops sentinel's process-global rule and
// statistic for the resource, so a rule removed from the document does not
// outlive its counter.
func (l *flowLimiter) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.closed = true
	if l.loaded {
		_, _ = flow.LoadRulesOfResource(l.resource, nil)
	}
	l.policy, l.geom, l.loaded = ratelimit.Policy{}, geometry{}, false
	return nil
}

// geometry is the unit-normalized view of a policy: the statistic interval
// sentinel counts over, the threshold that fills it, and whether the policy
// queues.
type geometry struct {
	statMs    uint32
	threshold float64 // units per statMs
	queue     bool
}

// spacingFor is the time one charge of n units occupies at the configured pace.
// It is the same interval sentinel's Throttling computes, so a retry lands on
// the next turn instead of polling.
func (g geometry) spacingFor(n int) time.Duration {
	if g.statMs == 0 || g.threshold <= 0 || n <= 0 {
		return 0
	}
	ms := math.Ceil(float64(n) / g.threshold * float64(g.statMs))
	return time.Duration(ms) * time.Millisecond
}

// geometryFor normalizes the neutral knobs.
//
// UNIT NORMALIZATION is load-bearing: RateLimit is per second while sentinel's
// Threshold is per StatIntervalInMs — the two agree at the default 1s interval
// and diverge silently everywhere else, so the threshold is scaled once here.
//
// Sentinel counts whole charges: its reject check is `count + n > threshold`
// and count is an integer, so a fractional threshold floors. Growing the
// interval to the smallest one that holds a whole number of charges keeps the
// pace exact — a sub-unit rate gets an interval long enough for one charge, and
// a fractional rate like 1.5/s gets a two-charge interval instead of silently
// serving 1/s.
//
// Warm-up cannot take that adjustment: its ramp is per second, so a fractional
// warm-up rate is floored by the same check (10.5/s serves 10/s).
func geometryFor(p ratelimit.Policy) geometry {
	if p.WarmUp > 0 {
		// Warm-up is a per-second ramp (see [Provider.Validate]): the interval
		// stays one second, the threshold is the rate, and rate-limit-max-wait
		// is dropped — the ramp bounds admission better than the queue would.
		return geometry{statMs: 1000, threshold: p.RateLimit}
	}
	ms := p.Window.Milliseconds()
	if ms <= 0 {
		ms = 1000
	}
	// Grow the interval to the smallest one that holds a whole number of
	// charges at RateLimit (see the doc comment). The epsilon snaps a value
	// that float error left a hair above an integer.
	charges := math.Ceil(p.RateLimit*float64(ms)/1000 - 1e-9)
	if charges < 1 {
		charges = 1
	}
	if need := int64(math.Ceil(charges * 1000 / p.RateLimit)); ms < need {
		ms = need
	}
	return geometry{
		statMs:    uint32(ms),
		threshold: p.RateLimit * float64(ms) / 1000,
		queue:     p.MaxWait > 0,
	}
}

// flowRule translates policy into one sentinel flow rule for scope.
//
// Warm-up wins over queueing: sentinel pairs WarmUp only with Reject, so a
// policy setting both gets warm-up with immediate rejection.
func flowRule(scope string, p ratelimit.Policy, g geometry) *flow.Rule {
	rule := &flow.Rule{
		Resource:               scope,
		TokenCalculateStrategy: flow.Direct,
		ControlBehavior:        flow.Reject,
		Threshold:              g.threshold,
		StatIntervalInMs:       g.statMs,
	}
	if p.WarmUp > 0 {
		rule.TokenCalculateStrategy = flow.WarmUp
		cold := p.ColdFactor
		if cold <= 1 { // 0 is the neutral default; 1 degenerates the ramp
			cold = 3
		}
		rule.WarmUpColdFactor = uint32(cold)
		rule.WarmUpPeriodSec = uint32(math.Ceil(p.WarmUp.Seconds()))
		if rule.WarmUpPeriodSec == 0 {
			rule.WarmUpPeriodSec = 1
		}
		return rule
	}
	if p.MaxWait > 0 {
		// The pacing decision only: a zero queueing budget makes sentinel
		// reject the charge whose turn has not come yet, and Allow does the
		// waiting (see [flowLimiter.Allow]).
		rule.ControlBehavior = flow.Throttling
		rule.MaxQueueingTimeMs = 0
	}
	return rule
}
