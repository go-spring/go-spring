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

package circuitbreaker

import (
	"context"
	"errors"
	"testing"

	"go-spring.org/cloud/governance/capability/ratelimit"
	"go-spring.org/cloud/governance/capability/source"
	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
	"go-spring.org/stdlib/testing/assert"
)

const doc = `
services[0].service=redis:cache
services[0].rules[0].action.exact=-
services[0].rules[0].error-threshold=1
services[0].rules[0].open-duration=1m

services[0].rules[1].action.prefix=GET /
services[0].rules[1].error-threshold=100
`

func TestDocumentBinds(t *testing.T) {
	d, err := source.Parse[resilience.BreakerSettings]("breaker.properties", []byte(doc), "")
	assert.Error(t, err).Nil()

	assert.Number(t, len(d.Services)).Equal(1)
	assert.Number(t, len(d.Services[0].Rules)).Equal(2)
	assert.That(t, d.Services[0].Rules[0].ActionMatch.Exact).Equal("-")
	assert.Number(t, d.Services[0].Rules[0].ErrorThreshold).Equal(1)
	assert.That(t, d.Services[0].Rules[1].ActionMatch.Prefix).Equal("GET /")
	assert.Number(t, d.Services[0].Rules[1].ErrorThreshold).Equal(100)
}

// TestDocumentRejectsInvalidRules pins the binding boundary: conf.Bind runs the
// data-plane Validate, so a rule the breaker cannot build is rejected where the
// document is read. The rule matrix itself lives in resilience's own tests.
func TestDocumentRejectsInvalidRules(t *testing.T) {
	_, err := source.Parse[resilience.BreakerSettings]("breaker.properties", []byte(`
services[0].service=svc
services[0].rules[0].action.exact=-
services[0].rules[0].breaker-strategy=slow-call
`), "")
	assert.Error(t, err).NotNil()
}

// TestInterfaceRuleBeatsServiceFallback pins the precedence shared by every
// resilience stage: the most specific matching rule governs a call, and a
// service-scope rule is the fallback for actions no interface rule matches.
func TestInterfaceRuleBeatsServiceFallback(t *testing.T) {
	d, err := source.Parse[resilience.BreakerSettings]("breaker.properties", []byte(doc), "")
	assert.Error(t, err).Nil()

	factories, err := ratelimit.NewFactory([]ratelimit.Provider{ratelimit.NewLocalProvider()})
	if err != nil {
		t.Fatal(err)
	}
	mgr, err := resilience.NewManager(factories)
	if err != nil {
		t.Fatal(err)
	}
	src := source.NewPushSource(d)
	if _, err := NewCenter(context.Background(), mgr, src); err != nil {
		t.Fatal(err)
	}

	e := mgr.Wrap("redis:cache", nil, resilience.TimeoutRetry{})
	boom := errors.New("boom")
	call := func(action string, fn func() error) error {
		return e.Execute(context.Background(), chain.Operation{
			Service: "redis:cache",
			Request: chain.Request{Action: action},
		}, new(chain.Recorder), func(context.Context, *chain.Round) error { return fn() })
	}

	// The interface rule (prefix "GET /", threshold 100) governs GET /x even
	// though the service rule (threshold 1) also matches: one failure does not
	// trip it, so the next call still reaches the unit.
	assert.Error(t, call("GET /x", func() error { return boom })).Is(boom)
	assert.Error(t, call("GET /x", func() error { return nil })).Nil()

	// The service rule is the FALLBACK: POST /y matches no interface rule, so
	// the threshold-1 service breaker governs and one failure trips it.
	assert.Error(t, call("POST /y", func() error { return boom })).Is(boom)
	assert.Error(t, call("POST /y", func() error { return nil })).Is(chain.ErrCircuitOpen)
}
