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

package StarterTDengine

import (
	"testing"

	taosws "github.com/taosdata/driver-go/v3/taosWS"
	"go-spring.org/cloud/security"
	"go-spring.org/spring/conf"
	"go-spring.org/stdlib/flatten"
	"go-spring.org/stdlib/testing/assert"
)

// TestValidateTLS pins which keys of the shared tls block the taosWS driver
// can honour: enabled and insecure-skip-verify pass, while the driver has no
// hook for CA/cert/key/server-name and those are rejected at bind time.
func TestValidateTLS(t *testing.T) {
	assert.Error(t, (Config{TLS: security.TLSConfig{Enabled: true, InsecureSkipVerify: true}}).Validate()).Nil()

	for _, cfg := range []security.TLSConfig{
		{Enabled: true, CAFile: "ca.pem"},
		{Enabled: true, CertFile: "client.pem"},
		{Enabled: true, KeyFile: "client.key"},
		{Enabled: true, ServerName: "tdengine.local"},
	} {
		err := (Config{TLS: cfg}).Validate()
		assert.That(t, err != nil).True()
		assert.String(t, err.Error()).Contains("taosWS")
	}

	p := flatten.NewProperties(map[string]string{
		"spring.tdengine.main.dsn":         "root:taosdata@ws(127.0.0.1:6041)/power",
		"spring.tdengine.main.tls.enabled": "true",
		"spring.tdengine.main.tls.ca-file": "ca.pem",
	})
	err := conf.BindEach(p, "${spring.tdengine}", func(string, Config) error { return nil })
	assert.That(t, err != nil).True()
}

// TestApplyTLS maps the supported keys onto the driver config: enabled forces
// wss on both single-endpoint (Net) and multi-endpoint (Endpoints) DSNs, and
// insecure-skip-verify sets SkipVerify.
func TestApplyTLS(t *testing.T) {
	single, err := taosws.ParseDSN("root:taosdata@ws(127.0.0.1:6041)/power")
	assert.Error(t, err).Nil()
	assert.Error(t, applyTLS(single, security.TLSConfig{Enabled: true, InsecureSkipVerify: true})).Nil()
	assert.That(t, single.Net).Equal("wss")
	assert.That(t, single.SkipVerify).True()

	multi, err := taosws.ParseDSN("root:taosdata@ws(127.0.0.1:6041,127.0.0.2:6042)/power")
	assert.Error(t, err).Nil()
	assert.That(t, len(multi.Endpoints)).Equal(2)
	assert.Error(t, applyTLS(multi, security.TLSConfig{Enabled: true})).Nil()
	assert.That(t, multi.Net).Equal("wss")
	for _, ep := range multi.Endpoints {
		assert.String(t, ep).Contains("wss://")
	}

	plain, err := taosws.ParseDSN("root:taosdata@ws(127.0.0.1:6041)/power")
	assert.Error(t, err).Nil()
	assert.Error(t, applyTLS(plain, security.TLSConfig{})).Nil()
	assert.That(t, plain.Net).Equal("ws")
	assert.That(t, plain.SkipVerify).False()
}
