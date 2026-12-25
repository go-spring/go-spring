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

package httpserver

import (
	"testing"
	"time"

	"go-spring.org/cloud/security"
	"go-spring.org/spring/conf"
	"go-spring.org/stdlib/flatten"
	"go-spring.org/stdlib/testing/assert"
)

type embeddedConfig struct {
	TransportConfig
	Driver string `value:"${driver:=}"`
}

func TestTransportConfigDefaults(t *testing.T) {
	p := flatten.NewPropertiesStorage(flatten.MapProperties(map[string]any{
		"addr":   "127.0.0.1:8000",
		"driver": "api",
	}))
	var c embeddedConfig
	assert.That(t, conf.Bind(p, &c)).Nil()
	assert.String(t, c.Driver).Equal("api")
	assert.String(t, c.Addr).Equal("127.0.0.1:8000")
	assert.Number(t, c.ReadTimeout).Equal(5 * time.Second)
	assert.Number(t, c.WriteTimeout).Equal(5 * time.Second)
	assert.Number(t, c.IdleTimeout).Equal(60 * time.Second)
	assert.That(t, c.TLS.Enabled).False()
}

func TestTransportConfigOverrides(t *testing.T) {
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
	var c embeddedConfig
	assert.That(t, conf.Bind(p, &c)).Nil()
	assert.String(t, c.Addr).Equal(":9000")
	assert.Number(t, c.ReadTimeout).Equal(3 * time.Second)
	assert.Number(t, c.WriteTimeout).Equal(4 * time.Second)
	assert.Number(t, c.IdleTimeout).Equal(7 * time.Second)
	assert.That(t, c.TLS).Equal(security.TLSConfig{
		Enabled:  true,
		CertFile: "/cert.pem",
		KeyFile:  "/key.pem",
		CAFile:   "/ca.pem",
	})
}

func TestTransportConfigAddrRequired(t *testing.T) {
	p := flatten.NewPropertiesStorage(flatten.MapProperties(map[string]any{}))
	var c embeddedConfig
	assert.Error(t, conf.Bind(p, &c)).Matches("addr")
}
