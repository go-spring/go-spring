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

package StarterNacos

import (
	"testing"
	"time"

	"go-spring.org/spring/conf"
	"go-spring.org/stdlib/flatten"
	"go-spring.org/stdlib/testing/assert"
)

// TestSettingsBindFlatWhenEmbedded pins the contract every capability starter
// relies on: an ANONYMOUS embedding keeps the connection keys at the enclosing
// block's level — no extra `nacos.` segment appears — and the capability's own
// key (`group` here) binds beside them. Every key is spelled out so a mistyped
// tag is caught here rather than in production.
func TestSettingsBindFlatWhenEmbedded(t *testing.T) {
	type capabilityConfig struct {
		Settings
		Group string `value:"${group:=DEFAULT_GROUP}"`
	}

	p := flatten.MapProperties(map[string]any{
		"server":       "127.0.0.1:8848, 10.0.0.2:8848",
		"namespace":    "ns",
		"username":     "u",
		"password":     "p",
		"timeout":      "3s",
		"scheme":       "https",
		"context-path": "/custom",
		"grpc-port":    "9848",
		"log-dir":      "/var/log/nacos",
		"cache-dir":    "/var/cache/nacos",
		"log-level":    "warn",
		"tls.enabled":  "true",
		"tls.ca-file":  "/ca.pem",
		"group":        "G",
	})
	var c capabilityConfig
	assert.That(t, conf.Bind(p, &c)).Nil()

	assert.That(t, c.Servers).Equal([]string{"127.0.0.1:8848", "10.0.0.2:8848"})
	assert.String(t, c.Namespace).Equal("ns")
	assert.String(t, c.Username).Equal("u")
	assert.String(t, c.Password).Equal("p")
	assert.Number(t, int64(c.Timeout)).Equal(int64(3 * time.Second))
	assert.String(t, c.Scheme).Equal("https")
	assert.String(t, c.ContextPath).Equal("/custom")
	assert.Number(t, int64(c.GRPCPort)).Equal(9848)
	assert.String(t, c.LogDir).Equal("/var/log/nacos")
	assert.String(t, c.CacheDir).Equal("/var/cache/nacos")
	assert.String(t, c.LogLevel).Equal("warn")
	assert.That(t, c.TLS.Enabled).True()
	assert.String(t, c.TLS.CAFile).Equal("/ca.pem")
	assert.String(t, c.Group).Equal("G")
}

// TestSettingsDefaults pins the documented "only `server` is required" contract:
// a minimal block binds, and every omitted key lands on its stated default.
// Timeout matters most here — it is OURS (5s), not the SDK's 10s.
func TestSettingsDefaults(t *testing.T) {
	type capabilityConfig struct {
		Settings
	}
	p := flatten.MapProperties(map[string]any{
		"server": "10.0.0.1:8848",
	})
	var c capabilityConfig
	assert.That(t, conf.Bind(p, &c)).Nil()

	assert.That(t, c.Servers).Equal([]string{"10.0.0.1:8848"})
	assert.String(t, c.Namespace).Equal("")
	assert.String(t, c.Username).Equal("")
	assert.String(t, c.Password).Equal("")
	assert.Number(t, int64(c.Timeout)).Equal(int64(5 * time.Second))
	assert.String(t, c.Scheme).Equal("")
	assert.String(t, c.ContextPath).Equal("")
	assert.Number(t, int64(c.GRPCPort)).Equal(0)
	assert.String(t, c.LogDir).Equal("")
	assert.String(t, c.CacheDir).Equal("")
	assert.String(t, c.LogLevel).Equal("")
	assert.That(t, c.TLS.Enabled).False()
}

// TestSettingsBindServerList pins the ONE-key cluster shorthand: the `server`
// property key binds either a single address or a comma-separated list into
// Servers, with each entry trimmed. A missing key fails binding, not
// construction.
func TestSettingsBindServerList(t *testing.T) {
	type capabilityConfig struct {
		Settings
	}
	bind := func(value string) (capabilityConfig, error) {
		var c capabilityConfig
		p := flatten.MapProperties(map[string]any{"server": value})
		return c, conf.Bind(p, &c)
	}

	c, err := bind("10.0.0.1:8848, 10.0.0.2:8848")
	assert.That(t, err).Nil()
	assert.That(t, c.Servers).Equal([]string{"10.0.0.1:8848", "10.0.0.2:8848"})

	c, err = bind("10.0.0.1:8848")
	assert.That(t, err).Nil()
	assert.That(t, c.Servers).Equal([]string{"10.0.0.1:8848"})

	// Required without a default: a missing key fails on "is not set", an
	// empty value fails the len expression — both at binding time.
	_, err = bind("")
	assert.Error(t, err).Matches("validation failed")

	var missing capabilityConfig
	err = conf.Bind(flatten.MapProperties(map[string]any{}), &missing)
	assert.Error(t, err).Matches("is not set")
}

// TestSettingsRejectsBadLogLevel pins the log-level rule at binding time.
func TestSettingsRejectsBadLogLevel(t *testing.T) {
	var c struct{ Settings }
	p := flatten.MapProperties(map[string]any{"server": "10.0.0.1:8848", "log-level": "verbose"})
	assert.Error(t, conf.Bind(p, &c)).Matches("validation failed")
}
