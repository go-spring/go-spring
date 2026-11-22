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

package StarterGoRedis

import (
	"context"
	"errors"
	"net"
	"testing"

	"go-spring.org/cloud/governance"
	"go-spring.org/cloud/governance/capability/matcher"
	"go-spring.org/cloud/governance/capability/ratelimit"
	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	"go-spring.org/cloud/governance/dataplane/outbound/connpool"
	clientfault "go-spring.org/cloud/governance/dataplane/outbound/fault"
	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
	gredis "go-spring.org/cloud/redis"
	"go-spring.org/cloud/traffic"
	"go-spring.org/stdlib/testing/assert"
)

// testProp is the process traffic convention these fixtures run under.
var testProp = traffic.NewDefaultPropagator(traffic.DefaultBinding())

// goRedisTestRuntime builds the minimal runtime the family constructor
// derives its executor from, over the caller's (document-loaded) manager.
func goRedisTestRuntime(m *resilience.Manager) *governance.Runtime {
	return &governance.Runtime{
		Resilience:  m,
		ClientFault: clientfault.NewManager(),
		Traffic:     testProp,
	}
}

// stubTerminal stands where the go-redis terminal sits: it counts rounds and
// returns the canned error, so the policy behavior around it is what's under
// test.
type stubTerminal struct {
	calls int
	err   error
}

func (s *stubTerminal) Do(_ context.Context, _ string, b *gredis.CmdBase) error {
	s.calls++
	b.SetResult(nil, s.err)
	return s.err
}

func (s *stubTerminal) Batch(_ context.Context, _ string, cmds []*gredis.CmdBase) error {
	s.calls++
	for _, b := range cmds {
		b.SetResult(nil, s.err)
	}
	return s.err
}
func (*stubTerminal) Close() error              { return nil }
func (*stubTerminal) Stats() connpool.PoolStats { return connpool.PoolStats{} }

func newRunner(t *testing.T, p any) (*gredis.Client, *stubTerminal) {
	fact, err := ratelimit.NewFactory([]ratelimit.Provider{ratelimit.NewLocalProvider()})
	if err != nil {
		t.Fatal(err)
	}
	m, err := resilience.NewManager(fact)
	if err != nil {
		t.Fatal(err)
	}
	switch v := p.(type) {
	case nil:
	case resilience.TimeoutRetry:
		assert.Error(t, m.ApplyTimeoutRetry(resilience.TimeoutRetrySettings{Services: []resilience.TimeoutRetryService{{
			Service: "redis:test",
			Rules: []resilience.TimeoutRetryRule{{
				ActionMatch:  matcher.ActionMatch{Exact: matcher.ServiceScopeAction},
				TimeoutRetry: v,
			}},
		}}})).Nil()
	case resilience.BreakerPolicy:
		assert.Error(t, m.ApplyBreaker(resilience.BreakerSettings{Services: []resilience.BreakerService{{
			Service: "redis:test",
			Rules: []resilience.BreakerRule{{
				ActionMatch:   matcher.ActionMatch{Exact: matcher.ServiceScopeAction},
				BreakerPolicy: v,
			}},
		}}})).Nil()
	case ratelimit.Policy:
		assert.Error(t, m.ApplyRateLimit(resilience.RateLimitSettings{Services: []resilience.RateLimitService{{
			Service: "redis:test",
			Rules: []resilience.RateLimitRule{{
				ActionMatch: matcher.ActionMatch{Exact: matcher.ServiceScopeAction},
				Policy:      v,
			}},
		}}})).Nil()
	}
	stub := &stubTerminal{}
	return gredis.NewClient(goRedisTestRuntime(m), gredis.ClientConfig{System: "redis", Service: "redis:test"}, stub), stub
}

// TestRedisNilNeverTripsBreaker is the redis-specific nuance the family must
// get right: a cache miss ([gredis.ErrNil]) is a normal outcome, not a
// failure, so no amount of misses may open the circuit.
func TestRedisNilNeverTripsBreaker(t *testing.T) {
	c, stub := newRunner(t, resilience.BreakerPolicy{ErrorThreshold: 2})
	stub.err = gredis.ErrNil
	for range 10 {
		_, err := c.NewCommand("get", "k").Result(context.Background())
		assert.Error(t, err).Is(gredis.ErrNil)
	}
	// A subsequent real command still runs (breaker never opened).
	stub.err = nil
	_, err := c.NewCommand("get", "k").Result(context.Background())
	assert.Error(t, err).Nil()
}

// TestRealErrorsTripBreaker confirms genuine failures still open the circuit
// and the rejection is surfaced to the caller.
func TestRealErrorsTripBreaker(t *testing.T) {
	c, stub := newRunner(t, resilience.BreakerPolicy{ErrorThreshold: 2})
	stub.err = errors.New("connection reset")

	_, err := c.NewCommand("get", "k").Result(context.Background())
	assert.Error(t, err).Is(stub.err)
	_, err = c.NewCommand("get", "k").Result(context.Background())
	assert.Error(t, err).Is(stub.err)

	// Breaker now open: the command is short-circuited before the terminal.
	calls := stub.calls
	_, err = c.NewCommand("get", "k").Result(context.Background())
	assert.Error(t, err).Is(chain.ErrCircuitOpen)
	assert.Number(t, stub.calls).Equal(calls)
}

// TestRateLimitRejects confirms the flow-control path: once the burst is
// spent, further commands are rejected as rate-limited without reaching the
// terminal.
func TestRateLimitRejects(t *testing.T) {
	c, stub := newRunner(t, ratelimit.Policy{Limiter: ratelimit.TokenBucketAlgorithm, RateLimit: 1, Burst: 2})

	// The bucket starts empty (Guava pay-for-previous): the first command is
	// granted and owes one pace of wait, so the next one is refused.
	_, err := c.NewCommand("ping").Result(context.Background())
	assert.Error(t, err).Nil()
	_, err = c.NewCommand("ping").Result(context.Background())
	assert.Error(t, err).Is(chain.ErrRateLimited)
	assert.That(t, stub.calls).Equal(1) // the rejected command never reached the terminal
}

// TestTransientErrorIsRetried proves the transport class reaches the retry
// loop while the caller still receives the original error.
func TestTransientErrorIsRetried(t *testing.T) {
	c, stub := newRunner(t, resilience.TimeoutRetry{Retry: resilience.Retry{MaxRetries: 2}})
	stub.err = &net.OpError{Op: "dial", Net: "tcp", Err: errors.New("connection refused")}
	_, err := c.NewCommand("get", "k").Result(context.Background())
	assert.Error(t, err).Is(stub.err)
	assert.Number(t, stub.calls).Equal(3)
}
