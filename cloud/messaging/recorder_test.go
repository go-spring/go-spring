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
	"errors"
	"sync"
	"testing"

	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/testing/assert"
)

func TestRecorderRecordsPerTopicInOrder(t *testing.T) {
	r := NewRecorder()
	ctx := context.Background()
	assert.That(t, r.Publish(ctx, "orders", &Message{Payload: []byte("a")})).Nil()
	assert.That(t, r.Publish(ctx, "events", &Message{Payload: []byte("b")})).Nil()
	assert.That(t, r.Publish(ctx, "orders", &Message{Payload: []byte("c")})).Nil()

	// Topics is publish order across topics, one entry per publish.
	assert.That(t, r.Topics()).Equal([]string{"orders", "events", "orders"})
	assert.That(t, len(r.Messages("orders"))).Equal(2)
	assert.That(t, string(r.Messages("orders")[0].Payload)).Equal("a")
	assert.That(t, string(r.Messages("orders")[1].Payload)).Equal("c")
	assert.That(t, len(r.Messages("missing"))).Equal(0)
}

func TestRecorderCopiesAtPublishTime(t *testing.T) {
	r := NewRecorder()
	msg := &Message{Payload: []byte("original"), Headers: map[string]string{"traceparent": "00-1"}}
	assert.That(t, r.Publish(context.Background(), "orders", msg)).Nil()

	// Mutating the published message afterwards must not rewrite the record.
	msg.Payload[0] = 'X'
	msg.Headers["traceparent"] = "changed"

	got := r.Messages("orders")[0]
	assert.That(t, string(got.Payload)).Equal("original")
	assert.That(t, got.Header("traceparent")).Equal("00-1")

	// Messages hands out copies too.
	got.Payload[0] = 'Y'
	got.Headers["traceparent"] = "changed again"
	again := r.Messages("orders")[0]
	assert.That(t, string(again.Payload)).Equal("original")
	assert.That(t, again.Header("traceparent")).Equal("00-1")
}

func TestRecorderFailThenClear(t *testing.T) {
	r := NewRecorder()
	boom := errutil.Explain(nil, "broker down")
	r.Fail(boom)

	err := r.Publish(context.Background(), "orders", &Message{})
	assert.That(t, errors.Is(err, boom)).True()
	// A failed publish is not recorded.
	assert.That(t, len(r.Topics())).Equal(0)

	r.Fail(nil)
	assert.That(t, r.Publish(context.Background(), "orders", &Message{})).Nil()
	assert.That(t, len(r.Topics())).Equal(1)
}

func TestRecorderPublishAfterCloseFails(t *testing.T) {
	r := NewRecorder()
	assert.That(t, r.Close()).Nil()
	assert.That(t, r.Publish(context.Background(), "orders", &Message{})).NotNil()
	assert.That(t, len(r.Topics())).Equal(0)
}

func TestRecorderIsConcurrencySafe(t *testing.T) {
	r := NewRecorder()
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			assert.That(t, r.Publish(context.Background(), "orders", &Message{})).Nil()
		}()
	}
	wg.Wait()
	assert.That(t, len(r.Messages("orders"))).Equal(20)
}
