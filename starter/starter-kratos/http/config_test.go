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
package StarterKratosHTTP

import (
	"testing"
	"time"

	"go-spring.org/spring/conf"
	"go-spring.org/stdlib/flatten"
	"go-spring.org/stdlib/testing/assert"
)

// newTestConfig builds a Config with only the listen address set.
func newTestConfig(addr string) Config {
	return Config{Addr: addr}
}

// TestConfigDefaults pins the "only addr is required" contract: a minimal
// block binds and every omitted key lands on its documented default. Every
// key is spelled out so a mistyped tag is caught here rather than in
// production. TLS is off: a server without the block is exactly what it was
// before the block existed.
func TestConfigDefaults(t *testing.T) {
	p := flatten.MapProperties(map[string]any{
		"addr": ":8000",
	})
	var c Config
	assert.That(t, conf.Bind(p, &c)).Nil()
	assert.String(t, c.Addr).Equal(":8000")
	assert.String(t, c.Name).Equal("kratos-http")
	assert.String(t, c.Network).Equal("")
	assert.Number(t, c.Timeout).Equal(time.Second)
	assert.That(t, c.TLS.Enabled).False()
}

// TestConfigOverrides binds every key to a non-default value.
func TestConfigOverrides(t *testing.T) {
	p := flatten.MapProperties(map[string]any{
		"addr":                     "127.0.0.1:9000",
		"name":                     "demo-http",
		"network":                  "tcp",
		"tls.enabled":              "true",
		"tls.cert-file":            "/cert.pem",
		"tls.key-file":             "/key.pem",
		"tls.ca-file":              "/ca.pem",
		"tls.insecure-skip-verify": "true",
		"timeout":                  "3s",
	})
	var c Config
	assert.That(t, conf.Bind(p, &c)).Nil()
	assert.String(t, c.Addr).Equal("127.0.0.1:9000")
	assert.String(t, c.Name).Equal("demo-http")
	assert.String(t, c.Network).Equal("tcp")
	assert.Number(t, c.Timeout).Equal(time.Second * 3)
	assert.That(t, c.TLS.Enabled).True()
	assert.String(t, c.TLS.CertFile).Equal("/cert.pem")
	assert.String(t, c.TLS.KeyFile).Equal("/key.pem")
	assert.String(t, c.TLS.CAFile).Equal("/ca.pem")
	assert.That(t, c.TLS.InsecureSkipVerify).True()
}

// TestConfigAddrRequired: an empty block fails at bind, so a server can never
// come up on an address nobody configured.
func TestConfigAddrRequired(t *testing.T) {
	p := flatten.MapProperties(map[string]any{})
	var c Config
	assert.Error(t, conf.Bind(p, &c)).Matches("addr")
}
