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
	"testing"

	"github.com/eclipse/paho.golang/paho"
	"go-spring.org/starter-mqtt/common"
	"go-spring.org/stdlib/testing/assert"
)

// fromPublish maps user properties to headers and lifts the reserved key
// property back into Message.Key instead of exposing it as an application
// header.
func TestFromPublishLiftsKeyAndHeaders(t *testing.T) {
	p := &paho.Publish{
		Topic:   "sensors/temp",
		Payload: []byte("21.5"),
		Properties: &paho.PublishProperties{User: paho.UserProperties{
			{Key: "from", Value: "sensor-1"},
			{Key: common.HeaderMsgKey, Value: "k1"},
		}},
	}
	m := fromPublish(p)
	assert.String(t, m.Key).Equal("k1")
	assert.String(t, m.Headers["from"]).Equal("sensor-1")
	_, exposed := m.Headers[common.HeaderMsgKey]
	assert.That(t, exposed).False()
}
