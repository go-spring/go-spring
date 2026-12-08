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

package StarterRabbitMQProducer

import (
	"testing"

	"go-spring.org/cloud/messaging"
	"go-spring.org/starter-rabbitmq/common"
	"go-spring.org/stdlib/testing/assert"
)

// The AMQP MessageId carries the envelope's unique message id, not the ordering
// key: a repeated Key must not turn into a repeated message id (dedup and
// tracing key on the latter). Key rides the reserved header instead.
func TestPublishingCarriesMessageIDAndKey(t *testing.T) {
	msg := &messaging.Message{
		Key:     "k1",
		Payload: []byte("21.5"),
		Headers: map[string]string{messaging.HeaderMessageID: "id-1", "from": "sensor-1"},
	}
	pub := publishingFor(msg)

	assert.String(t, pub.MessageId).Equal("id-1")
	assert.String(t, pub.Headers[common.HeaderMsgKey].(string)).Equal("k1")
	assert.String(t, pub.Headers["from"].(string)).Equal("sensor-1")
	// message-id also stays an ordinary header, so a consumer that reads only
	// headers sees the same id the broker indexes on.
	assert.String(t, pub.Headers[messaging.HeaderMessageID].(string)).Equal("id-1")
}

// An empty key adds no reserved header; the MessageId is still set.
func TestPublishingWithoutKey(t *testing.T) {
	msg := &messaging.Message{
		Payload: []byte("x"),
		Headers: map[string]string{messaging.HeaderMessageID: "id-1"},
	}
	pub := publishingFor(msg)
	assert.String(t, pub.MessageId).Equal("id-1")
	_, ok := pub.Headers[common.HeaderMsgKey]
	assert.That(t, ok).False()
}
