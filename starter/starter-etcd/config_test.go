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

package StarterEtcd

import (
	"testing"
	"time"

	"go-spring.org/spring/conf"
	"go-spring.org/stdlib/flatten"
	"go-spring.org/stdlib/testing/assert"
)

// TestSettingsBindFlatWhenEmbedded pins the contract every capability starter
// relies on: an ANONYMOUS embedding keeps the connection keys at the enclosing
// block's level — no extra `etcd.` segment appears — and the capability's own
// key (`ttl` here) binds beside them. Every key is spelled out so a mistyped
// tag is caught here rather than in production.
func TestSettingsBindFlatWhenEmbedded(t *testing.T) {
	type capabilityConfig struct {
		Settings
		TTL time.Duration `value:"${ttl:=15s}"`
	}

	p := flatten.NewPropertiesStorage(flatten.MapProperties(map[string]any{
		"endpoints":    "127.0.0.1:2379, 10.0.0.2:2379",
		"username":     "u",
		"password":     "p",
		"dial-timeout": "3s",
		"tls.enabled":  "true",
		"tls.ca-file":  "/ca.pem",
		"ttl":          "30s",
	}))
	var c capabilityConfig
	assert.That(t, conf.Bind(p, &c)).Nil()

	assert.Slice(t, c.Endpoints).Equal([]string{"127.0.0.1:2379", "10.0.0.2:2379"})
	assert.String(t, c.Username).Equal("u")
	assert.String(t, c.Password).Equal("p")
	assert.Number(t, int64(c.DialTimeout)).Equal(int64(3 * time.Second))
	assert.That(t, c.TLS.Enabled).True()
	assert.String(t, c.TLS.CAFile).Equal("/ca.pem")
	assert.Number(t, int64(c.TTL)).Equal(int64(30 * time.Second))
}

// TestSettingsDefaults pins the documented "only `endpoints` is required"
// contract: a minimal block binds, and every omitted key lands on its stated
// default.
func TestSettingsDefaults(t *testing.T) {
	type capabilityConfig struct {
		Settings
	}
	p := flatten.NewPropertiesStorage(flatten.MapProperties(map[string]any{
		"endpoints": "10.0.0.1:2379",
	}))
	var c capabilityConfig
	assert.That(t, conf.Bind(p, &c)).Nil()

	assert.Slice(t, c.Endpoints).Equal([]string{"10.0.0.1:2379"})
	assert.String(t, c.Username).Equal("")
	assert.String(t, c.Password).Equal("")
	assert.Number(t, int64(c.DialTimeout)).Equal(int64(5 * time.Second))
	assert.That(t, c.TLS.Enabled).False()
}

// TestSettingsBindEndpointsList pins the ONE-key cluster shorthand: the
// `endpoints` property key binds either a single address or a comma-separated
// list, with each entry trimmed. A missing key fails binding, not
// construction.
func TestSettingsBindEndpointsList(t *testing.T) {
	type capabilityConfig struct {
		Settings
	}
	bind := func(value string) (capabilityConfig, error) {
		var c capabilityConfig
		p := flatten.NewPropertiesStorage(flatten.MapProperties(map[string]any{"endpoints": value}))
		return c, conf.Bind(p, &c)
	}

	c, err := bind("10.0.0.1:2379, 10.0.0.2:2379")
	assert.That(t, err).Nil()
	assert.Slice(t, c.Endpoints).Equal([]string{"10.0.0.1:2379", "10.0.0.2:2379"})

	c, err = bind("10.0.0.1:2379")
	assert.That(t, err).Nil()
	assert.Slice(t, c.Endpoints).Equal([]string{"10.0.0.1:2379"})

	// Required without a default: a missing key fails on "does not exist", an
	// empty value fails the len expression — both at binding time.
	_, err = bind("")
	assert.Error(t, err).Matches("validation failed")

	var missing capabilityConfig
	err = conf.Bind(flatten.NewPropertiesStorage(flatten.MapProperties(map[string]any{})), &missing)
	assert.Error(t, err).Matches("does not exist")
}
