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

package StarterS3

import (
	"context"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"go-spring.org/cloud/governance/capability/ratelimit"
	"go-spring.org/cloud/governance/dataplane/outbound"
	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
	"go-spring.org/cloud/security"
	"go-spring.org/cloud/traffic"
	"go-spring.org/spring/conf"
	"go-spring.org/stdlib/flatten"
	"go-spring.org/stdlib/testing/assert"
)

// TestValidateTLS pins the one conflict rule: an enabled tls block needs
// HTTPS, so use-ssl=false is rejected at bind time instead of silently
// dropping every certificate key on a plaintext connection.
func TestValidateTLS(t *testing.T) {
	assert.Error(t, (Config{UseSSL: true, TLS: security.TLSConfig{Enabled: true}}).Validate()).Nil()
	assert.Error(t, (Config{UseSSL: true}).Validate()).Nil()
	assert.Error(t, (Config{UseSSL: false}).Validate()).Nil()

	err := (Config{UseSSL: false, TLS: security.TLSConfig{Enabled: true}}).Validate()
	assert.That(t, err != nil).True()
	assert.String(t, err.Error()).Contains("use-ssl")

	p := flatten.NewProperties(map[string]string{
		"spring.s3.main.endpoint":          "127.0.0.1:9000",
		"spring.s3.main.access-key-id":     "ak",
		"spring.s3.main.secret-access-key": "sk",
		"spring.s3.main.tls.enabled":       "true",
	})
	err = conf.BindEach(p, "${spring.s3}", func(string, Config) error { return nil })
	assert.That(t, err != nil).True()
}

// TestDefaultDriverAppliesTLS pins the mapping: the shared tls block lands on
// the connection pool's TLSClientConfig, and a certificate that cannot be loaded
// fails construction instead of falling back to the system roots.
func TestDefaultDriverAppliesTLS(t *testing.T) {
	fact, err := ratelimit.NewFactory([]ratelimit.Provider{ratelimit.NewLocalProvider()})
	assert.Error(t, err).Nil()
	res, err := resilience.NewManager(fact)
	assert.Error(t, err).Nil()
	runtime := &outbound.Runtime{
		Resilience: res,
		Traffic:    traffic.NewDefaultPropagator(traffic.DefaultBinding()),
	}

	srv := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer srv.Close()
	caFile := filepath.Join(t.TempDir(), "ca.pem")
	pemBytes := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})
	assert.Error(t, os.WriteFile(caFile, pemBytes, 0o600)).Nil()

	cfg := Config{
		Endpoint:        "127.0.0.1:9000",
		AccessKeyID:     "ak",
		SecretAccessKey: "sk",
		UseSSL:          true,
		TLS:             security.TLSConfig{Enabled: true, CAFile: caFile, ServerName: "s3.local"},
	}
	c, err := DefaultDriver{}.CreateClient(context.Background(), "test", cfg, runtime)
	assert.Error(t, err).Nil()
	pool := c.dyn.Base().(*Transport)
	assert.That(t, pool.TLSClientConfig != nil).True()
	assert.That(t, pool.TLSClientConfig.RootCAs != nil).True()
	assert.That(t, pool.TLSClientConfig.ServerName).Equal("s3.local")
	assert.Error(t, c.Close()).Nil()

	bad := cfg
	bad.TLS.CAFile = filepath.Join(t.TempDir(), "missing.pem")
	_, err = DefaultDriver{}.CreateClient(context.Background(), "test", bad, runtime)
	assert.That(t, err != nil).True()
}
