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

package StarterElasticsearch

import (
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"go-spring.org/cloud/security"
	"go-spring.org/stdlib/testing/assert"
)

// TestValidateTLS pins the bind-time rules of the TLS surface: the shared block
// alone is valid, the fingerprint must be a SHA256 hex digest, and an enabled
// tls block conflicts with certificate-fingerprint because both decide how the
// server certificate is verified.
func TestValidateTLS(t *testing.T) {
	base := Config{Addresses: []string{"https://127.0.0.1:9200"}}

	ok := base
	ok.TLS = security.TLSConfig{Enabled: true, CAFile: "ca.pem", ServerName: "es.local"}
	assert.Error(t, ok.Validate()).Nil()

	fpOnly := base
	fpOnly.CertificateFingerprint = hex.EncodeToString(make([]byte, sha256.Size))
	assert.Error(t, fpOnly.Validate()).Nil()

	conflict := ok
	conflict.CertificateFingerprint = hex.EncodeToString(make([]byte, sha256.Size))
	assert.String(t, conflict.Validate().Error()).Contains("certificate-fingerprint")

	bad := base
	bad.CertificateFingerprint = "not-hex"
	assert.String(t, bad.Validate().Error()).Contains("SHA256")
}

// TestPoolTLSConfig pins that the shared tls block lands on the pool's
// TLSClientConfig and governs a real TLS handshake: a private CA is trusted,
// while the default root store rejects the self-signed server.
func TestPoolTLSConfig(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	caFile := writeCAFile(t, srv.Certificate())

	pool, err := newPool(Config{TLS: security.TLSConfig{Enabled: true, CAFile: caFile}})
	assert.Error(t, err).Nil()
	assert.That(t, pool.TLSClientConfig != nil).True()
	assert.That(t, pool.TLSClientConfig.RootCAs != nil).True()

	resp, err := (&http.Client{Transport: pool}).Get(srv.URL)
	assert.Error(t, err).Nil()
	_ = resp.Body.Close()
	assert.That(t, resp.StatusCode).Equal(http.StatusOK)

	untrusted, err := newPool(Config{})
	assert.Error(t, err).Nil()
	_, err = (&http.Client{Transport: untrusted}).Get(srv.URL)
	assert.That(t, err != nil).True()

	_, err = newPool(Config{TLS: security.TLSConfig{Enabled: true, CAFile: filepath.Join(t.TempDir(), "missing.pem")}})
	assert.That(t, err != nil).True()
}

// TestFingerprintPinsCert pins that certificate-fingerprint is actually
// enforced by the pool: the digest of the server certificate is accepted and a
// different digest fails the handshake.
func TestFingerprintPinsCert(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	sum := sha256.Sum256(srv.Certificate().Raw)
	pool, err := newPool(Config{CertificateFingerprint: hex.EncodeToString(sum[:])})
	assert.Error(t, err).Nil()
	resp, err := (&http.Client{Transport: pool}).Get(srv.URL)
	assert.Error(t, err).Nil()
	_ = resp.Body.Close()
	assert.That(t, resp.StatusCode).Equal(http.StatusOK)

	wrong, err := newPool(Config{CertificateFingerprint: hex.EncodeToString(make([]byte, sha256.Size))})
	assert.Error(t, err).Nil()
	_, err = (&http.Client{Transport: wrong}).Get(srv.URL)
	assert.That(t, err != nil).True()
	assert.String(t, err.Error()).Contains("fingerprint mismatch")

	_, err = newPool(Config{CertificateFingerprint: "not-hex"})
	assert.String(t, err.Error()).Contains("SHA256")
}

// writeCAFile writes cert as a PEM bundle into a temporary file and returns
// its path.
func writeCAFile(t *testing.T, cert *x509.Certificate) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "ca.pem")
	pemBytes := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Raw})
	if err := os.WriteFile(p, pemBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}
