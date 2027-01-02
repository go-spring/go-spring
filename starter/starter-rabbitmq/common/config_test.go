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

package common

import (
	"testing"
	"time"

	"go-spring.org/spring/conf"
	"go-spring.org/stdlib/flatten"
	"go-spring.org/stdlib/testing/assert"
)

// TestBindHeartbeat: a negative heartbeat is refused at bind. 0 keeps its
// meaning: the SDK's 10s DialConfig default is filled in.
func TestBindHeartbeat(t *testing.T) {
	var bad ConnConfig
	p := flatten.MapProperties(map[string]any{"url": "amqp://127.0.0.1:5672/", "heartbeat": "-1s"})
	assert.Error(t, conf.Bind(p, &bad)).Matches("ConnConfig.Heartbeat")

	for _, value := range []string{"0", "30s"} {
		var c ConnConfig
		p := flatten.MapProperties(map[string]any{"url": "amqp://127.0.0.1:5672/", "heartbeat": value})
		assert.That(t, conf.Bind(p, &c)).Nil()
	}
	var c ConnConfig
	p = flatten.MapProperties(map[string]any{"url": "amqp://127.0.0.1:5672/"})
	assert.That(t, conf.Bind(p, &c)).Nil()
	assert.Number(t, c.Heartbeat).Equal(10 * time.Second)
}
