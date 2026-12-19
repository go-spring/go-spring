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

package StarterHTTPServer

import (
	"testing"
	"time"

	"go-spring.org/cloud/httpserver"
	"go-spring.org/spring/conf"
	"go-spring.org/stdlib/flatten"
	"go-spring.org/stdlib/testing/assert"
)

// newTestConfig builds a Config with only the listen address set.
func newTestConfig(addr string) Config {
	return Config{TransportConfig: httpserver.TransportConfig{Addr: addr}}
}

// TestConfigDefaults checks the documented defaults when only addr is set.
func TestConfigDefaults(t *testing.T) {
	p := flatten.NewPropertiesStorage(flatten.MapProperties(map[string]any{
		"addr": "127.0.0.1:8000",
	}))
	var cfg Config
	assert.That(t, conf.Bind(p, &cfg)).Nil()
	assert.String(t, cfg.Addr).Equal("127.0.0.1:8000")
	assert.Number(t, cfg.ReadTimeout).Equal(time.Second * 5)
	assert.Number(t, cfg.WriteTimeout).Equal(time.Second * 5)
	assert.Number(t, cfg.IdleTimeout).Equal(time.Second * 60)
	assert.That(t, cfg.TLS.Enabled).False()
}

// TestConfigOverrides checks every key against a non-default value.
func TestConfigOverrides(t *testing.T) {
	p := flatten.NewPropertiesStorage(flatten.MapProperties(map[string]any{
		"addr":          ":9000",
		"read-timeout":  "3s",
		"write-timeout": "4s",
		"idle-timeout":  "7s",
		"tls.enabled":   "true",
		"tls.cert-file": "/cert.pem",
		"tls.key-file":  "/key.pem",
		"tls.ca-file":   "/ca.pem",
	}))
	var cfg Config
	assert.That(t, conf.Bind(p, &cfg)).Nil()
	assert.String(t, cfg.Addr).Equal(":9000")
	assert.Number(t, cfg.ReadTimeout).Equal(time.Second * 3)
	assert.Number(t, cfg.WriteTimeout).Equal(time.Second * 4)
	assert.Number(t, cfg.IdleTimeout).Equal(time.Second * 7)
	assert.That(t, cfg.TLS.Enabled).True()
	assert.String(t, cfg.TLS.CertFile).Equal("/cert.pem")
	assert.String(t, cfg.TLS.KeyFile).Equal("/key.pem")
	assert.String(t, cfg.TLS.CAFile).Equal("/ca.pem")
}

// TestConfigAddrRequired rejects a missing address.
func TestConfigAddrRequired(t *testing.T) {
	p := flatten.NewPropertiesStorage(flatten.MapProperties(map[string]any{}))
	var cfg Config
	assert.Error(t, conf.Bind(p, &cfg)).Matches("addr")
}
