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
package StarterGoZeroREST

import (
	"go-spring.org/spring/conf"
	"go-spring.org/stdlib/flatten"
	"go-spring.org/stdlib/testing/assert"
	"testing"
)

// TestConfigDefaults pins the "only addr is required" contract: a minimal
// block binds and every omitted key lands on its documented default. Every key
// is spelled out so a mistyped tag is caught here rather than in production.
func TestConfigDefaults(t *testing.T) {
	p := flatten.NewPropertiesStorage(flatten.MapProperties(map[string]any{
		"addr": "127.0.0.1:8888",
	}))
	var c Config
	assert.That(t, conf.Bind(p, &c)).Nil()
	assert.String(t, c.Driver).Equal("")
	assert.String(t, c.Addr).Equal("127.0.0.1:8888")
	assert.String(t, c.Name).Equal("go-zero")
}

// TestConfigOverrides binds every key to a non-default value.
func TestConfigOverrides(t *testing.T) {
	p := flatten.NewPropertiesStorage(flatten.MapProperties(map[string]any{
		"driver": "myDriver",
		"addr":   ":9000",
		"name":   "greet",
	}))
	var c Config
	assert.That(t, conf.Bind(p, &c)).Nil()
	assert.String(t, c.Driver).Equal("myDriver")
	assert.String(t, c.Addr).Equal(":9000")
	assert.String(t, c.Name).Equal("greet")
}

// TestConfigAddrRequired: an empty block fails at bind, so a server can never
// come up on an address nobody configured.
func TestConfigAddrRequired(t *testing.T) {
	p := flatten.NewPropertiesStorage(flatten.MapProperties(map[string]any{}))
	var c Config
	assert.Error(t, conf.Bind(p, &c)).Matches("addr")
}

// TestNewServerBadAddr: an Addr that is not host:port fails at construction.
func TestNewServerBadAddr(t *testing.T) {
	_, err := Config{Addr: "127.0.0.1"}.RestConf()
	assert.Error(t, err).Matches("go-zero rest: parse addr")

	_, err = Config{Addr: "127.0.0.1:http"}.RestConf()
	assert.Error(t, err).Matches("go-zero rest: invalid port")
}

// TestNewServerHostPort: an empty host means all interfaces (0.0.0.0), which
// go-zero's RestConf needs spelled out.
func TestNewServerHostPort(t *testing.T) {
	c := Config{Addr: ":8888"}
	host, port, err := c.hostPort()
	assert.That(t, err).Nil()
	assert.String(t, host).Equal("0.0.0.0")
	assert.Number(t, port).Equal(8888)
}
