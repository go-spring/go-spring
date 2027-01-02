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

package StarterMQTTConsumer

import (
	"context"
	"testing"

	"go-spring.org/cloud/governance/capability/ratelimit"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/cloud/governance/dataplane/inbound/admission"
	serverfault "go-spring.org/cloud/governance/dataplane/inbound/fault"
	"go-spring.org/cloud/traffic"
	"go-spring.org/starter-mqtt/common"
	"go-spring.org/stdlib/testing/assert"
)

// TestInboundMiddlewareRunsHandler pins that a delivery runs through the
// consumer's inbound handle and reaches the handler.
func TestInboundMiddlewareRunsHandler(t *testing.T) {
	factories, err := ratelimit.NewFactory([]ratelimit.Provider{ratelimit.NewLocalProvider()})
	if err != nil {
		t.Fatal(err)
	}
	m, err := admission.NewManager(factories)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = m.Close() }()
	inb, err := inbound.Over(common.System, "mqtt:svc", m, nil, serverfault.NewManager())
	if err != nil {
		t.Fatal(err)
	}
	c := &Consumer{inb: inb, prop: traffic.NewDefaultPropagator(traffic.DefaultBinding())}

	ran := false
	err = inbound.Chain(func(context.Context) error {
		ran = true
		return nil
	}, c.inboundMiddleware("sensors/temp"))(context.Background())
	assert.Error(t, err).Nil()
	assert.That(t, ran).True()
}

// TestOperationVocabulary pins what a publish and a consume declare: the span
// name, the family metric prefix and the access tag. The observer emits from
// this operation, so this is the contract.

// A non-empty group becomes an MQTT 5 shared subscription; an empty group is a
// plain subscription. The registry is keyed by the delivered topic, so only the
// SUBSCRIBE string carries the prefix.
func TestSharedSubscriptionTopic(t *testing.T) {
	shared := sharedTopicOf("sensors/temp", "workers")
	assert.String(t, shared).Equal("$share/workers/sensors/temp")

	plain := sharedTopicOf("sensors/temp", "")
	assert.String(t, plain).Equal("sensors/temp")
}
