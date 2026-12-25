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

package StarterRocketMQConsumer

import (
	"context"
	"testing"

	"github.com/apache/rocketmq-client-go/v2/primitive"
	"go-spring.org/cloud/propagate"
	"go-spring.org/cloud/traffic"
	"go-spring.org/stdlib/testing/assert"
)

// TestFromMessageExt covers the envelope mapping, including the load-test
// marker header the driver propagates through user properties.
func TestFromMessageExt(t *testing.T) {
	ext := &primitive.MessageExt{}
	ext.Topic = "hello"
	ext.Body = []byte("value")
	ext.StoreTimestamp = 1700000000000
	ext.WithKeys([]string{"k1"})
	ext.WithProperty("from", "examples/basic/wiring_test.go")

	prop := traffic.NewDefaultPropagator(traffic.DefaultBinding())
	c := propagate.StringMap{}
	prop.Inject(prop.WithKind(context.Background(), traffic.KindLoadTest), c)
	for k, v := range c {
		ext.WithProperty(k, v)
	}

	msg := fromMessageExt(ext)
	assert.That(t, msg.Key).Equal("k1")
	assert.That(t, string(msg.Payload)).Equal("value")
	assert.That(t, msg.Headers["from"]).Equal("examples/basic/wiring_test.go")
	roundTrip := prop.Extract(context.Background(), propagate.StringMap(msg.Headers))
	assert.That(t, traffic.IsLoadTest(roundTrip, prop)).True()
	assert.That(t, msg.Timestamp.UnixMilli()).Equal(int64(1700000000000))
}
