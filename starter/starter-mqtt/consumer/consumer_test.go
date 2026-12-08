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

	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/stdlib/testing/assert"
)

// With no observer attached (a standalone, non-container consumer) the consume
// seam runs the handler inline, unobserved. The publish seam is not exercised
// here because it needs a live connection manager.
func TestGuardedConsumeRunsInlineWithoutObserver(t *testing.T) {
	c := &Consumer{}

	ran := false
	err := inbound.Chain(func(context.Context) error {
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
	shared, err := sharedTopicOf("sensors/temp", "workers")
	assert.Error(t, err).Nil()
	assert.String(t, shared).Equal("$share/workers/sensors/temp")

	plain, err := sharedTopicOf("sensors/temp", "")
	assert.Error(t, err).Nil()
	assert.String(t, plain).Equal("sensors/temp")

	// '/' separates the shared-subscription prefix, so it cannot be part of the
	// group name.
	_, err = sharedTopicOf("sensors/temp", "a/b")
	assert.Error(t, err).NotNil()
}
