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

package StarterGormSQLServer

import (
	"strings"
	"testing"
	"time"

	"go-spring.org/spring/conf"
	"go-spring.org/stdlib/flatten"
	"go-spring.org/stdlib/testing/assert"
)

// TestBindTimeouts: a negative dial-timeout or connect-timeout used to reach
// the DSN as 0, which the driver reads as "no timeout". Binding refuses it
// now; 0 still leaves the driver default in place.
func TestBindTimeouts(t *testing.T) {
	cases := []struct{ key, field string }{
		{"dial-timeout", "DialTimeout"},
		{"connect-timeout", "ConnectTimeout"},
	}
	for _, tc := range cases {
		var bad Config
		p := flatten.MapProperties(map[string]any{"user": "sa", "password": "p", "db": "app", "host": "127.0.0.1", tc.key: "-1s"})
		assert.Error(t, conf.Bind(p, &bad)).Matches("Config." + tc.field)

		var zero Config
		p = flatten.MapProperties(map[string]any{"user": "sa", "password": "p", "db": "app", "host": "127.0.0.1", tc.key: "0"})
		assert.That(t, conf.Bind(p, &zero)).Nil()
		assert.Number(t, zero.DialTimeout).Equal(time.Duration(0))
		assert.Number(t, zero.ConnectTimeout).Equal(time.Duration(0))
		assert.That(t, strings.Contains(zero.DSN(), "timeout")).False()
	}
}
