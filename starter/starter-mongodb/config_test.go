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
package StarterMongoDB

import (
	"testing"
	"time"

	"go-spring.org/spring/conf"
	"go-spring.org/stdlib/flatten"
	"go-spring.org/stdlib/testing/assert"
)

// TestBindTimeouts: a negative dial-timeout, server-selection-timeout or
// max-conn-idle-time used to be dropped by the >0 guards in newClient (and a
// negative one still reached the net.Dialer). Binding refuses it now; 0 keeps
// its meaning per key.
func TestBindTimeouts(t *testing.T) {
	cases := []struct{ key, field string }{
		{"dial-timeout", "DialTimeout"},
		{"server-selection-timeout", "ServerSelectionTimeout"},
		{"max-conn-idle-time", "MaxConnIdleTime"},
	}
	for _, tc := range cases {
		var bad Config
		p := flatten.MapProperties(map[string]any{"uri": "mongodb://127.0.0.1:27017", tc.key: "-1s"})
		assert.Error(t, conf.Bind(p, &bad)).Matches("Config." + tc.field)
	}

	var c Config
	p := flatten.MapProperties(map[string]any{"uri": "mongodb://127.0.0.1:27017", "server-selection-timeout": "0", "max-conn-idle-time": "0"})
	assert.That(t, conf.Bind(p, &c)).Nil()
	assert.Number(t, c.DialTimeout).Equal(10 * time.Second)
	assert.Number(t, c.ServerSelectionTimeout).Equal(time.Duration(0))
	assert.Number(t, c.MaxConnIdleTime).Equal(time.Duration(0))
}
