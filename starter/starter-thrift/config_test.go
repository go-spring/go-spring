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

package StarterThrift

import (
	"context"
	"testing"
	"time"

	"github.com/apache/thrift/lib/go/thrift"
	"go-spring.org/cloud/security"
	"go-spring.org/spring/conf"
	"go-spring.org/stdlib/flatten"
	"go-spring.org/stdlib/testing/assert"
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
	assert.String(t, c.Driver).Equal("")
	assert.String(t, c.Addr).Equal("127.0.0.1:8000")
	assert.Number(t, c.ClientTimeout).Equal(time.Duration(0))
	assert.String(t, c.Protocol).Equal("binary")
	assert.String(t, c.Transport).Equal("none")
	assert.Number(t, c.BufferSize).Equal(4096)
	assert.That(t, c.TLS.Enabled).False()
}

// TestConfigOverrides binds every key to a non-default value.
func TestConfigOverrides(t *testing.T) {
	p := flatten.NewPropertiesStorage(flatten.MapProperties(map[string]any{
		"driver":         "myDriver",
		"addr":           ":9000",
		"client-timeout": "30s",
		"protocol":       "compact",
		"transport":      "framed",
		"buffer-size":    8192,
		"tls.enabled":    "true",
		"tls.cert-file":  "/cert.pem",
		"tls.key-file":   "/key.pem",
		"tls.ca-file":    "/ca.pem",
	}))
	var c Config
	assert.That(t, conf.Bind(p, &c)).Nil()
	assert.String(t, c.Driver).Equal("myDriver")
	assert.String(t, c.Addr).Equal(":9000")
	assert.Number(t, c.ClientTimeout).Equal(time.Second * 30)
	assert.String(t, c.Protocol).Equal("compact")
	assert.String(t, c.Transport).Equal("framed")
	assert.Number(t, c.BufferSize).Equal(8192)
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

// TestNewServerRejectsUnknownWireSettings: an unknown protocol or transport
// name fails at construction, not at startup.
func TestNewServerRejectsUnknownWireSettings(t *testing.T) {
	_, err := DefaultDriver{}.CreateServer(context.Background(), "", Config{Addr: "127.0.0.1:0", Protocol: "xml"})
	assert.Error(t, err).Matches("unknown thrift protocol")
	_, err = DefaultDriver{}.CreateServer(context.Background(), "", Config{Addr: "127.0.0.1:0", Transport: "udp"})
	assert.Error(t, err).Matches("unknown thrift transport")
}

// TestServerTLSMisconfigured: TLS enabled without a readable pair fails when
// Serve binds the listener. Thrift loads the pair lazily on Listen, so the
// error surfaces from Run on the first start instead of at construction.
func TestServerTLSMisconfigured(t *testing.T) {
	s, err := DefaultDriver{}.CreateServer(context.Background(), "", Config{Addr: "127.0.0.1:0", TLS: security.TLSConfig{Enabled: true}})
	s.SetProcessor(echoProcessor{})
	assert.That(t, err).Nil()
	err = s.Run(context.Background(), firedSignal{})
	assert.Error(t, err).Matches("failed to serve on")
}

var _ thrift.TProcessor = echoProcessor{}
