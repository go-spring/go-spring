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

package StarterGRPCServer

import (
	"testing"
	"time"

	"go-spring.org/cloud/security"
	"go-spring.org/spring/conf"
	"go-spring.org/stdlib/flatten"
	"go-spring.org/stdlib/testing/assert"
)

// newTestConfig builds a Config with only the listen address set.
func newTestConfig(addr string) Config {
	return Config{Addr: addr}
}

// TestConfigDefaults pins the "only addr is required" contract: a minimal
// block binds and every omitted key stays at zero, i.e. the gRPC default.
// Every key is spelled out so a mistyped tag is caught here rather than in
// production.
func TestConfigDefaults(t *testing.T) {
	p := flatten.MapProperties(map[string]any{
		"addr": "127.0.0.1:8000",
	})
	var c Config
	assert.That(t, conf.Bind(p, &c)).Nil()
	assert.String(t, c.Addr).Equal("127.0.0.1:8000")
	assert.Number(t, c.ConnectionTimeout).Equal(time.Duration(0))
	assert.Number(t, c.MaxRecvMsgSize).Equal(0)
	assert.Number(t, c.MaxSendMsgSize).Equal(0)
	assert.Number(t, c.MaxConcurrentStreams).Equal(uint32(0))
	assert.Number(t, c.Keepalive.Time).Equal(time.Duration(0))
	assert.Number(t, c.Keepalive.Timeout).Equal(time.Duration(0))
	assert.Number(t, c.Keepalive.MaxConnectionIdle).Equal(time.Duration(0))
	assert.Number(t, c.Keepalive.MaxConnectionAge).Equal(time.Duration(0))
	assert.That(t, c.TLS.Enabled).False()
}

// TestConfigOverrides binds every key to a non-default value, including the
// nested keepalive and tls blocks.
func TestConfigOverrides(t *testing.T) {
	p := flatten.MapProperties(map[string]any{
		"addr":                          ":9000",
		"connection-timeout":            "5s",
		"max-recv-msg-size":             1024,
		"max-send-msg-size":             2048,
		"max-concurrent-streams":        64,
		"keepalive.time":                "1m",
		"keepalive.timeout":             "20s",
		"keepalive.max-connection-idle": "3m",
		"keepalive.max-connection-age":  "2m",
		"tls.enabled":                   "true",
		"tls.cert-file":                 "/cert.pem",
		"tls.key-file":                  "/key.pem",
		"tls.ca-file":                   "/ca.pem",
	})
	var c Config
	assert.That(t, conf.Bind(p, &c)).Nil()
	assert.String(t, c.Addr).Equal(":9000")
	assert.Number(t, c.ConnectionTimeout).Equal(time.Second * 5)
	assert.Number(t, c.MaxRecvMsgSize).Equal(1024)
	assert.Number(t, c.MaxSendMsgSize).Equal(2048)
	assert.Number(t, c.MaxConcurrentStreams).Equal(uint32(64))
	assert.Number(t, c.Keepalive.Time).Equal(time.Minute)
	assert.Number(t, c.Keepalive.Timeout).Equal(time.Second * 20)
	assert.Number(t, c.Keepalive.MaxConnectionIdle).Equal(time.Minute * 3)
	assert.Number(t, c.Keepalive.MaxConnectionAge).Equal(time.Minute * 2)
	assert.That(t, c.TLS.Enabled).True()
	assert.String(t, c.TLS.CertFile).Equal("/cert.pem")
	assert.String(t, c.TLS.KeyFile).Equal("/key.pem")
	assert.String(t, c.TLS.CAFile).Equal("/ca.pem")
}

// TestConfigAddrRequired: an empty block fails at bind, so a server can never
// come up on an address nobody configured.
func TestConfigAddrRequired(t *testing.T) {
	p := flatten.MapProperties(map[string]any{})
	var c Config
	assert.Error(t, conf.Bind(p, &c)).Matches("addr")
}

// TestServerOptionsTLSMisconfigured: TLS enabled without a readable pair fails at
// construction, not at startup.
func TestServerOptionsTLSMisconfigured(t *testing.T) {
	_, err := Config{Addr: "127.0.0.1:0", TLS: security.TLSConfig{Enabled: true}}.ServerOptions()
	assert.Error(t, err).Matches("grpc: build TLS")
}

// TestConfigRejectsNegativeKnobs: a negative size, timeout or keepalive value
// used to be dropped by the >0 guards without a word. Binding refuses it now,
// naming the field; zero still means "keep gRPC's default".
func TestConfigRejectsNegativeKnobs(t *testing.T) {
	cases := []struct {
		key, field string
		bad        any
	}{
		{"connection-timeout", "ConnectionTimeout", "-1s"},
		{"max-recv-msg-size", "MaxRecvMsgSize", -1},
		{"max-send-msg-size", "MaxSendMsgSize", -1},
		{"keepalive.time", "Keepalive.Time", "-1s"},
		{"keepalive.timeout", "Keepalive.Timeout", "-1s"},
		{"keepalive.max-connection-idle", "Keepalive.MaxConnectionIdle", "-1s"},
		{"keepalive.max-connection-age", "Keepalive.MaxConnectionAge", "-1s"},
	}
	for _, tc := range cases {
		t.Run(tc.key, func(t *testing.T) {
			var c Config
			p := flatten.MapProperties(map[string]any{"addr": "127.0.0.1:8000", tc.key: tc.bad})
			assert.Error(t, conf.Bind(p, &c)).Matches("Config." + tc.field)
		})
	}
	var c Config
	p := flatten.MapProperties(map[string]any{"addr": "127.0.0.1:8000", "connection-timeout": "0", "max-recv-msg-size": 0})
	assert.That(t, conf.Bind(p, &c)).Nil()
}
