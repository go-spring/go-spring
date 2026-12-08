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

package StarterRabbitMQConsumer

import (
	"testing"

	amqp "github.com/rabbitmq/amqp091-go"
	"go-spring.org/starter-rabbitmq/common"
	"go-spring.org/stdlib/testing/assert"
)

// Consume lifts the reserved key header back into Message.Key and does not
// expose it as an application header.
func TestFromDeliveryLiftsKey(t *testing.T) {
	d := &amqp.Delivery{
		Body:      []byte("21.5"),
		MessageId: "id-1",
		Headers: amqp.Table{
			common.HeaderMsgKey: "k1",
			"from":              "sensor-1",
		},
	}
	m := fromDelivery(d)

	assert.String(t, m.Key).Equal("k1")
	assert.String(t, m.Headers["from"]).Equal("sensor-1")
	_, exposed := m.Headers[common.HeaderMsgKey]
	assert.That(t, exposed).False()
}
