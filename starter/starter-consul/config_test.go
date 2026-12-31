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
	"time"

	"go-spring.org/spring/conf"
	"go-spring.org/stdlib/flatten"
	"go-spring.org/stdlib/testing/assert"
)

// TestSettingsBindFlatWhenEmbedded pins the contract every capability starter
// relies on: an ANONYMOUS embedding keeps the connection keys at the enclosing
// block's level — no extra `consul.` segment appears — and the capability's own
// key (`ttl` here) binds beside them. Every key is spelled out so a mistyped
// tag is caught here rather than in production.
func TestSettingsBindFlatWhenEmbedded(t *testing.T) {
	type capabilityConfig struct {
		Settings
		TTL int `value:"${ttl:=15}"`
	}

	p := flatten.MapProperties(map[string]any{
		"address":     "127.0.0.1:8500",
		"scheme":      "https",
		"token":       "t",
		"datacenter":  "dc1",
		"namespace":   "ns",
		"tls.enabled": "true",
		"tls.ca-file": "/ca.pem",
		"ttl":         "30",
	})
	var c capabilityConfig
	assert.That(t, conf.Bind(p, &c)).Nil()

	assert.String(t, c.Address).Equal("127.0.0.1:8500")
	assert.String(t, c.Scheme).Equal("https")
	assert.String(t, c.Token).Equal("t")
	assert.String(t, c.Datacenter).Equal("dc1")
	assert.String(t, c.Namespace).Equal("ns")
	assert.That(t, c.TLS.Enabled).True()
	assert.String(t, c.TLS.CAFile).Equal("/ca.pem")
	assert.Number(t, c.TTL).Equal(30)
}

// TestSettingsDefaults pins the documented "only `address` is required"
// contract: a minimal block binds, and every omitted key lands on its stated
// default.
func TestSettingsDefaults(t *testing.T) {
	type capabilityConfig struct {
		Settings
	}
	p := flatten.MapProperties(map[string]any{
		"address": "10.0.0.1:8500",
	})
	var c capabilityConfig
	assert.That(t, conf.Bind(p, &c)).Nil()

	assert.String(t, c.Address).Equal("10.0.0.1:8500")
	assert.String(t, c.Scheme).Equal("http")
	assert.String(t, c.Token).Equal("")
	assert.String(t, c.Datacenter).Equal("")
	assert.String(t, c.Namespace).Equal("")
	assert.That(t, c.TLS.Enabled).False()
}

// TestSettingsRequiresAddress pins the one required field: a missing key fails
// on "is not set", an empty value fails the expression — both at binding
// time, so a block that forgot its agent address never boots.
func TestSettingsRequiresAddress(t *testing.T) {
	var missing struct{ Settings }
	err := conf.Bind(flatten.MapProperties(map[string]any{}), &missing)
	assert.Error(t, err).Matches("is not set")

	var empty struct{ Settings }
	err = conf.Bind(flatten.MapProperties(map[string]any{"address": ""}), &empty)
	assert.Error(t, err).Matches("validation failed")
}

// TestSettingsRejectsBadScheme pins the scheme rule at binding time.
func TestSettingsRejectsBadScheme(t *testing.T) {
	for _, scheme := range []string{"http", "https"} {
		var c struct{ Settings }
		err := conf.Bind(flatten.MapProperties(map[string]any{"address": "10.0.0.1:8500", "scheme": scheme}), &c)
		assert.That(t, err).Nil()
	}
	var c struct{ Settings }
	err := conf.Bind(flatten.MapProperties(map[string]any{"address": "10.0.0.1:8500", "scheme": "htps"}), &c)
	assert.Error(t, err).Matches("validation failed")
}

// TestProbeKeysBindFlatWithSettings pins the probe keys' contract: `ping` /
// `ping-timeout` live on Settings and bind beside the connection keys at the
// enclosing block's level.
func TestProbeKeysBindFlatWithSettings(t *testing.T) {
	type capabilityConfig struct {
		Settings
	}

	p := flatten.MapProperties(map[string]any{
		"address":      "127.0.0.1:8500",
		"ping":         "true",
		"ping-timeout": "2s",
	})
	var c capabilityConfig
	assert.That(t, conf.Bind(p, &c)).Nil()
	assert.That(t, c.Ping).True()
	assert.That(t, c.PingTimeout).Equal(2 * time.Second)
}
