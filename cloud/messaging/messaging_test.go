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

package messaging

import (
	"context"
	"testing"

	"go-spring.org/stdlib/testing/assert"
)

func TestMessage_Headers(t *testing.T) {
	var m Message
	assert.String(t, m.Header("k")).Equal("") // nil-safe
	m.SetHeader("traceparent", "00-abc-def-01")
	assert.String(t, m.Header("traceparent")).Equal("00-abc-def-01")

	var nilMsg *Message
	assert.String(t, nilMsg.Header("k")).Equal("")
}

// TestHandlerFuncPassesTopic proves the adapter carries the delivery's topic
// through untouched: a consumer tags each message with the subscription it came
// from, and the handler receives it verbatim.
func TestHandlerFuncPassesTopic(t *testing.T) {
	var gotTopic string
	var gotMsg *Message
	h := HandlerFunc(func(_ context.Context, topic string, msg *Message) error {
		gotTopic = topic
		gotMsg = msg
		return nil
	})

	msg := &Message{Key: "o-1", Payload: []byte("hello")}
	assert.Error(t, h.Handle(context.Background(), "orders", msg)).Nil()
	assert.String(t, gotTopic).Equal("orders")
	assert.That(t, gotMsg).Equal(msg)
}
