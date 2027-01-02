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

package StarterGoFrameHTTP

import (
	"testing"

	"go-spring.org/spring/conf"
	"go-spring.org/stdlib/flatten"
	"go-spring.org/stdlib/testing/assert"
)

// newTestConfig builds a Config with only the listen address set.
func newTestConfig(addr string) Config {
	return Config{Addr: addr}
}

// TestConfigDefaults pins the "only addr is required" contract: a minimal
// block binds and leaves name empty for the module to derive per entry.
func TestConfigDefaults(t *testing.T) {
	p := flatten.MapProperties(map[string]any{
		"addr": ":8000",
	})
	var c Config
	assert.That(t, conf.Bind(p, &c)).Nil()
	assert.String(t, c.Addr).Equal(":8000")
	assert.String(t, c.Name).Equal("")
}

// TestServerName: an unset name derives "<family>.<entry>" so entries never
// collide by default; an explicit name is kept as written.
func TestServerName(t *testing.T) {
	assert.String(t, serverName("api", "")).Equal("goframe-http.api")
	assert.String(t, serverName("api", "custom")).Equal("custom")
}

// TestConfigOverrides binds every key to a non-default value.
func TestConfigOverrides(t *testing.T) {
	p := flatten.MapProperties(map[string]any{
		"addr": ":9000",
		"name": "demo-http",
	})
	var c Config
	assert.That(t, conf.Bind(p, &c)).Nil()
	assert.String(t, c.Addr).Equal(":9000")
	assert.String(t, c.Name).Equal("demo-http")
}

// TestConfigAddrRequired: an empty block fails at bind, so a server can never
// come up on an address nobody configured.
func TestConfigAddrRequired(t *testing.T) {
	p := flatten.MapProperties(map[string]any{})
	var c Config
	assert.Error(t, conf.Bind(p, &c)).Matches("addr")
}
