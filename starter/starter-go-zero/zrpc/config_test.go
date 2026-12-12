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
package StarterGoZeroZRPC

import (
	"testing"

	"go-spring.org/spring/conf"
	"go-spring.org/stdlib/flatten"
	"go-spring.org/stdlib/testing/assert"
)

// TestConfigDefaults pins the "only addr is required" contract: a minimal
// block binds and every omitted key lands on its documented default. Every key
// is spelled out so a mistyped tag is caught here rather than in production.
func TestConfigDefaults(t *testing.T) {
	p := flatten.NewPropertiesStorage(flatten.MapProperties(map[string]any{
		"addr": "127.0.0.1:8081",
	}))
	var c Config
	assert.That(t, conf.Bind(p, &c)).Nil()
	assert.String(t, c.Addr).Equal("127.0.0.1:8081")
	assert.String(t, c.Name).Equal("go-zero")
}

// TestConfigOverrides binds every key to a non-default value.
func TestConfigOverrides(t *testing.T) {
	p := flatten.NewPropertiesStorage(flatten.MapProperties(map[string]any{
		"addr": "0.0.0.0:9000",
		"name": "greet-rpc",
	}))
	var c Config
	assert.That(t, conf.Bind(p, &c)).Nil()
	assert.String(t, c.Addr).Equal("0.0.0.0:9000")
	assert.String(t, c.Name).Equal("greet-rpc")
}

// TestConfigAddrRequired: an empty block fails at bind, so a server can never
// come up on an address nobody configured.
func TestConfigAddrRequired(t *testing.T) {
	p := flatten.NewPropertiesStorage(flatten.MapProperties(map[string]any{}))
	var c Config
	assert.Error(t, conf.Bind(p, &c)).Matches("addr")
}

// TestRpcServerConf: only the name and listen address are mapped; every other
// native field keeps its Go zero value.
func TestRpcServerConf(t *testing.T) {
	conf := Config{Addr: ":8081", Name: "greet"}.RpcServerConf()
	assert.String(t, conf.Name).Equal("greet")
	assert.String(t, conf.ListenOn).Equal(":8081")
	assert.That(t, conf.Health).False()
}
