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

package StarterConsul

import (
	"testing"

	"go-spring.org/cloud/security"
	"go-spring.org/spring/conf"
	"go-spring.org/stdlib/flatten"
	"go-spring.org/stdlib/testing/assert"
)

// TestSettingsBindFlatWhenEmbedded pins the contract every capability starter
// relies on: an ANONYMOUS embedding keeps the connection keys at the enclosing
// block's level — no extra `consul.` segment appears — and the capability's own
// key (`ttl` here) binds beside them.
func TestSettingsBindFlatWhenEmbedded(t *testing.T) {
	type capabilityConfig struct {
		Settings
		TTL int `value:"${ttl:=15}"`
	}

	p := flatten.NewPropertiesStorage(flatten.MapProperties(map[string]any{
		"address":     "127.0.0.1:8500",
		"token":       "t",
		"datacenter":  "dc1",
		"tls.enabled": "true",
		"ttl":         "30",
	}))
	var c capabilityConfig
	assert.That(t, conf.Bind(p, &c)).Nil()

	assert.String(t, c.Address).Equal("127.0.0.1:8500")
	assert.String(t, c.Token).Equal("t")
	assert.String(t, c.Datacenter).Equal("dc1")
	assert.That(t, c.TLS.Enabled).True()
	assert.Number(t, c.TTL).Equal(30)
}

// TestConfigMapsSettings pins the translation into the SDK config, including
// the scheme rule: TLS.Enabled implies https only when the scheme is http.
func TestConfigMapsSettings(t *testing.T) {
	cfg := Config(Settings{
		Address:    "10.0.0.1:8500",
		Scheme:     "http",
		Token:      "t",
		Datacenter: "dc1",
		Namespace:  "ns",
	})
	assert.String(t, cfg.Address).Equal("10.0.0.1:8500")
	assert.String(t, cfg.Scheme).Equal("http")
	assert.String(t, cfg.Token).Equal("t")
	assert.String(t, cfg.Datacenter).Equal("dc1")
	assert.String(t, cfg.Namespace).Equal("ns")
	assert.String(t, cfg.TLSConfig.CAFile).Equal("")

	cfg = Config(Settings{
		Address: "10.0.0.1:8500",
		Scheme:  "http",
		TLS:     security.TLSConfig{Enabled: true, CAFile: "/ca.pem", ServerName: "consul"},
	})
	assert.String(t, cfg.Scheme).Equal("https") // TLS enabled implies https
	assert.String(t, cfg.TLSConfig.Address).Equal("consul")
	assert.String(t, cfg.TLSConfig.CAFile).Equal("/ca.pem")

	// An explicitly named non-http scheme is left untouched.
	cfg = Config(Settings{
		Address: "10.0.0.1:8500",
		Scheme:  "https",
		TLS:     security.TLSConfig{Enabled: true},
	})
	assert.String(t, cfg.Scheme).Equal("https")
}
