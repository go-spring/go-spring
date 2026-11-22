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

package resilience

import (
	"testing"
	"time"

	"go-spring.org/cloud/governance/capability/matcher"
	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	"go-spring.org/stdlib/testing/assert"
)

// planFor is resolution's one reader of the static baseline; pin the three
// levels it walks. A test-only reader over the executor keeps this at the
// same altitude the call path uses.
func planForRule(e *Executor, op chain.Operation) TimeoutRetryRule {
	p := e.planFor(op)
	return TimeoutRetryRule{TimeoutRetry: TimeoutRetry{Timeout: p.timeout, ConnectTimeout: p.connect}}
}

// TestStaticDefaultIsLowestPrecedence pins the resolution order a call walks:
// a pushed rule beats the label's static baseline, the baseline beats zero.
// The baseline is what a starter seeds from its instance configuration at
// construction — the "sensible default in config, urgent adjustment through
// governance" split.
func TestStaticDefaultIsLowestPrecedence(t *testing.T) {
	m := newTestManager()
	defer m.Close()

	def := TimeoutRetry{Timeout: 3 * time.Second}
	e := m.mgr.Wrap("svc", nil, def)

	// No pushed rule: the static baseline applies.
	got := planForRule(e, chain.Operation{Service: "svc"})
	assert.Number(t, int64(got.Timeout)).Equal(int64(3 * time.Second))

	// A pushed rule wins over the baseline.
	assert.Error(t, m.ApplyTimeoutRetry(TimeoutRetrySettings{
		Services: []TimeoutRetryService{{
			Service: "svc",
			Rules:   []TimeoutRetryRule{{ActionMatch: matcher.ActionMatch{Exact: matcher.ServiceScopeAction}, TimeoutRetry: TimeoutRetry{Timeout: time.Second}}},
		}},
	})).Nil()
	got = planForRule(e, chain.Operation{Service: "svc"})
	assert.Number(t, int64(got.Timeout)).Equal(int64(time.Second))
}

// TestStaticDefaultIsOwnExecutorProperty pins that a declared baseline is
// the executor's own — nothing inherits it, nothing overrides it — and a
// zero baseline is no baseline.
func TestStaticDefaultIsOwnExecutorProperty(t *testing.T) {
	m := newTestManager()
	defer m.Close()

	e1 := m.mgr.Wrap("svc", nil, TimeoutRetry{Timeout: 3 * time.Second})
	got := planForRule(e1, chain.Operation{Service: "svc"})
	assert.Number(t, int64(got.Timeout)).Equal(int64(3 * time.Second))

	// A zero baseline ADOPTS the conservative floor: unbudgeted is not a
	// state the model offers.
	e2 := m.mgr.Wrap("svc", nil, TimeoutRetry{})
	got = planForRule(e2, chain.Operation{Service: "svc"})
	assert.Number(t, int64(got.Timeout)).Equal(int64(Conservative.Timeout))
	assert.Number(t, int64(got.ConnectTimeout)).Equal(int64(Conservative.ConnectTimeout))

	// Adoption is FIELD-WISE: a partial declaration keeps its own leg and
	// fills only the gap — the unset connect bound does not stay open.
	e3 := m.mgr.Wrap("svc", nil, TimeoutRetry{Timeout: 5 * time.Second})
	got = planForRule(e3, chain.Operation{Service: "svc"})
	assert.Number(t, int64(got.Timeout)).Equal(int64(5 * time.Second))
	assert.Number(t, int64(got.ConnectTimeout)).Equal(int64(Conservative.ConnectTimeout))
}
