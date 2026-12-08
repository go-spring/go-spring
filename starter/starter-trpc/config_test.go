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

package StarterTRPC

import (
	"testing"

	"go-spring.org/spring/conf"
	"go-spring.org/stdlib/flatten"
	"go-spring.org/stdlib/testing/assert"
	"trpc.group/trpc-go/trpc-go/server"
)

// TestConfigDefaults pins the "only addr is required" contract: a minimal
// block binds and every omitted key lands on its documented default. Every
// key is spelled out so a mistyped tag is caught here rather than in
// production.
func TestConfigDefaults(t *testing.T) {
	p := flatten.NewPropertiesStorage(flatten.MapProperties(map[string]any{
		"addr": "127.0.0.1:8000",
	}))
	var c Config
	assert.That(t, conf.Bind(p, &c)).Nil()
	assert.String(t, c.Addr).Equal("127.0.0.1:8000")
	assert.String(t, c.Name).Equal("trpc.helloworld.greet.GreetService")
	assert.String(t, c.Network).Equal("tcp")
	assert.String(t, c.Protocol).Equal("trpc")
}

// TestConfigOverrides binds every key to a non-default value.
func TestConfigOverrides(t *testing.T) {
	p := flatten.NewPropertiesStorage(flatten.MapProperties(map[string]any{
		"addr":     ":9000",
		"name":     "trpc.app.server.Service",
		"network":  "udp",
		"protocol": "trpc",
	}))
	var c Config
	assert.That(t, conf.Bind(p, &c)).Nil()
	assert.String(t, c.Addr).Equal(":9000")
	assert.String(t, c.Name).Equal("trpc.app.server.Service")
	assert.String(t, c.Network).Equal("udp")
	assert.String(t, c.Protocol).Equal("trpc")
}

// TestConfigAddrRequired: an empty block fails at bind, so a server can never
// come up on an address nobody configured.
func TestConfigAddrRequired(t *testing.T) {
	p := flatten.NewPropertiesStorage(flatten.MapProperties(map[string]any{}))
	var c Config
	assert.Error(t, conf.Bind(p, &c)).Matches("addr")
}

// TestNewServerRejectsBadAddr: an unparsable address fails at construction,
// so the server never starts on an address nobody meant.
func TestNewServerRejectsBadAddr(t *testing.T) {
	_, err := NewServer(Config{Addr: "no-port"}, func(*server.Server) {})
	assert.Error(t, err).Matches("failed to parse addr no-port")
	_, err = NewServer(Config{Addr: "127.0.0.1:70000"}, func(*server.Server) {})
	assert.Error(t, err).Matches("exceeds 65535")
}
