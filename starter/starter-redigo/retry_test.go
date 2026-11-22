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

package StarterRedigo

import (
	"context"
	"errors"
	"net"
	"testing"

	"github.com/gomodule/redigo/redis"
	"go-spring.org/cloud/governance/dataplane/outbound/connpool"

	"go-spring.org/cloud/governance"
	"go-spring.org/cloud/governance/capability/matcher"
	"go-spring.org/cloud/governance/capability/ratelimit"
	clientfault "go-spring.org/cloud/governance/dataplane/outbound/fault"
	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
	gredis "go-spring.org/cloud/redis"
	"go-spring.org/stdlib/testing/assert"
)

// newGovernedRuntime builds the minimal governance runtime the family
// constructor derives its executor from: a resilience manager (optionally the
// caller's, pre-loaded with documents), an unarmed fault manager, the test
// traffic convention. The pool observer stays nil — no metrics to report.
func newGovernedRuntime(t *testing.T, m *resilience.Manager) *governance.Runtime {
	t.Helper()
	if m == nil {
		fact, err := ratelimit.NewFactory([]ratelimit.Provider{ratelimit.NewLocalProvider()})
		if err != nil {
			t.Fatal(err)
		}
		m, err = resilience.NewManager(fact)
		if err != nil {
			t.Fatal(err)
		}
	}
	return &governance.Runtime{
		Resilience:  m,
		ClientFault: clientfault.NewManager(),
		Traffic:     testProp,
	}
}

// TestInterceptorRetriesTransient proves the transport class reaches the retry
// loop while the caller still receives the original error.
func TestInterceptorRetriesTransient(t *testing.T) {
	fact, err := ratelimit.NewFactory([]ratelimit.Provider{ratelimit.NewLocalProvider()})
	if err != nil {
		t.Fatal(err)
	}
	m, err := resilience.NewManager(fact)
	if err != nil {
		t.Fatal(err)
	}
	assert.Error(t, m.ApplyTimeoutRetry(resilience.TimeoutRetrySettings{Services: []resilience.TimeoutRetryService{{
		Service: "svc",
		Rules: []resilience.TimeoutRetryRule{{
			ActionMatch:  matcher.ActionMatch{Exact: matcher.ServiceScopeAction},
			TimeoutRetry: resilience.TimeoutRetry{Retry: resilience.Retry{MaxRetries: 2}},
		}},
	}}})).Nil()

	boom := &net.OpError{Op: "read", Net: "tcp", Err: errors.New("reset")}
	inner := &stubConn{err: boom}
	cpool, err := connpool.NewPool(connpool.PoolConfig[redis.Conn]{
		Dial:      func(context.Context, string) (redis.Conn, error) { return inner, nil },
		CloseConn: func(rc redis.Conn) error { return rc.Close() },
	})
	if err != nil {
		t.Fatal(err)
	}
	p := gredis.NewClient(newGovernedRuntime(t, m), gredis.ClientConfig{System: "redigo", Service: "svc"}, &terminal{cpool: cpool})

	_, seen := p.NewCommand("GET", []any{"k"}).Result(context.Background())
	assert.Error(t, seen).Is(boom)
	assert.Number(t, len(inner.calls)).Equal(3)
}
