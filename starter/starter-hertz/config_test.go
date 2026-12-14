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

package StarterHertz

import (
	"testing"
	"time"

	"go-spring.org/cloud/security"
	"go-spring.org/spring/conf"
	"go-spring.org/stdlib/flatten"
	"go-spring.org/stdlib/testing/assert"
)

// TestConfigDefaults pins the "only addr is required" contract: a minimal
// block binds and every omitted key lands on its documented default. Every key
// is spelled out so a mistyped tag is caught here rather than in production.
func TestConfigDefaults(t *testing.T) {
	p := flatten.NewPropertiesStorage(flatten.MapProperties(map[string]any{
		"addr": "127.0.0.1:8000",
	}))
	var c Config
	assert.That(t, conf.Bind(p, &c)).Nil()
	assert.String(t, c.RegisterFunc).Equal("")
	assert.String(t, c.Addr).Equal("127.0.0.1:8000")
	assert.Number(t, c.ReadTimeout).Equal(time.Second * 5)
	assert.Number(t, c.WriteTimeout).Equal(time.Second * 5)
	assert.Number(t, c.IdleTimeout).Equal(time.Second * 60)
	assert.That(t, c.TLS.Enabled).False()
}

// TestConfigOverrides binds every key to a non-default value.
func TestConfigOverrides(t *testing.T) {
	p := flatten.NewPropertiesStorage(flatten.MapProperties(map[string]any{
		"register-func": "myRegister",
		"addr":          ":9000",
		"read-timeout":  "3s",
		"write-timeout": "4s",
		"idle-timeout":  "7s",
		"tls.enabled":   "true",
		"tls.cert-file": "/cert.pem",
		"tls.key-file":  "/key.pem",
		"tls.ca-file":   "/ca.pem",
	}))
	var c Config
	assert.That(t, conf.Bind(p, &c)).Nil()
	assert.String(t, c.RegisterFunc).Equal("myRegister")
	assert.String(t, c.Addr).Equal(":9000")
	assert.Number(t, c.ReadTimeout).Equal(time.Second * 3)
	assert.Number(t, c.WriteTimeout).Equal(time.Second * 4)
	assert.Number(t, c.IdleTimeout).Equal(time.Second * 7)
	assert.That(t, c.TLS.Enabled).True()
	assert.String(t, c.TLS.CertFile).Equal("/cert.pem")
	assert.String(t, c.TLS.KeyFile).Equal("/key.pem")
	assert.String(t, c.TLS.CAFile).Equal("/ca.pem")
}

// TestConfigAddrRequired: an empty block fails at bind, so a server can never
// come up on an address nobody configured.
func TestConfigAddrRequired(t *testing.T) {
	p := flatten.NewPropertiesStorage(flatten.MapProperties(map[string]any{}))
	var c Config
	assert.Error(t, conf.Bind(p, &c)).Matches("addr")
}

// TestNewServerTLSMisconfigured: TLS enabled without a readable pair fails at
// construction, not on the first request.
func TestNewServerTLSMisconfigured(t *testing.T) {
	_, err := newServer("", Config{Addr: "127.0.0.1:0", TLS: security.TLSConfig{Enabled: true}},
		func(string, *Server) error { return nil })
	assert.Error(t, err).Matches("hertz: build TLS")
}
