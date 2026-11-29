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

	"go-spring.org/cloud/security"
	"go-spring.org/spring/conf"
	"go-spring.org/stdlib/flatten"
	"go-spring.org/stdlib/testing/assert"
)

// TestSettingsBindFlatWhenEmbedded pins the contract every capability starter
// relies on: an ANONYMOUS embedding keeps the connection keys at the enclosing
// block's level — no extra `nacos.` segment appears — and the capability's own
// key (`group` here) binds beside them.
func TestSettingsBindFlatWhenEmbedded(t *testing.T) {
	type capabilityConfig struct {
		Settings
		Group string `value:"${group:=DEFAULT_GROUP}"`
	}

	p := flatten.NewPropertiesStorage(flatten.MapProperties(map[string]any{
		"server":      "127.0.0.1:8848",
		"namespace":   "ns",
		"username":    "u",
		"timeout-ms":  "3000",
		"tls.enabled": "true",
		"group":       "G",
	}))
	var c capabilityConfig
	assert.That(t, conf.Bind(p, &c)).Nil()

	assert.String(t, c.Server).Equal("127.0.0.1:8848")
	assert.String(t, c.Namespace).Equal("ns")
	assert.String(t, c.Username).Equal("u")
	assert.Number(t, int64(c.TimeoutMs)).Equal(3000)
	assert.That(t, c.TLS.Enabled).True()
	assert.String(t, c.Group).Equal("G")
}

// TestClientParamMapsSettings pins the translation into the SDK's parameter
// block: host:port split, namespace/credentials/timeout copied, cache load
// disabled, and TLS mapped only when enabled.
func TestClientParamMapsSettings(t *testing.T) {
	p, err := ClientParam(Settings{
		Server:    "10.0.0.1:8848",
		Namespace: "ns",
		Username:  "u",
		Password:  "p",
		TimeoutMs: 3000,
	})
	assert.That(t, err).Nil()
	assert.Number(t, len(p.ServerConfigs)).Equal(1)
	assert.String(t, p.ServerConfigs[0].IpAddr).Equal("10.0.0.1")
	assert.Number(t, int64(p.ServerConfigs[0].Port)).Equal(8848)
	assert.String(t, p.ClientConfig.NamespaceId).Equal("ns")
	assert.String(t, p.ClientConfig.Username).Equal("u")
	assert.String(t, p.ClientConfig.Password).Equal("p")
	assert.Number(t, int64(p.ClientConfig.TimeoutMs)).Equal(3000)
	assert.That(t, p.ClientConfig.NotLoadCacheAtStart).True()
	assert.That(t, p.ClientConfig.TLSCfg.Enable).False()

	p, err = ClientParam(Settings{
		Server: "10.0.0.1:8848",
		TLS:    security.TLSConfig{Enabled: true, CAFile: "/ca.pem", ServerName: "nacos"},
	})
	assert.That(t, err).Nil()
	assert.That(t, p.ClientConfig.TLSCfg.Enable).True()
	assert.That(t, p.ClientConfig.TLSCfg.Appointed).True()
	assert.String(t, p.ClientConfig.TLSCfg.CaFile).Equal("/ca.pem")
	assert.String(t, p.ClientConfig.TLSCfg.ServerNameOverride).Equal("nacos")
}

// TestClientParamRejectsBadServer pins the boundary: a server without a port is
// a construction error, not a silent dial to nowhere.
func TestClientParamRejectsBadServer(t *testing.T) {
	_, err := ClientParam(Settings{Server: "nacos"})
	assert.Error(t, err).Matches("parse server")
}
