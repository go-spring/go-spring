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

package security

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTLSConfig_Build_Disabled(t *testing.T) {
	cfg, err := TLSConfig{Enabled: false, CertFile: "nope"}.BuildClient()
	assert.NoError(t, err)
	assert.Nil(t, cfg, "disabled TLS must return a nil *tls.Config")
}

func TestTLSConfig_Build_EnabledNoFiles(t *testing.T) {
	cfg, err := TLSConfig{Enabled: true, ServerName: "peer", InsecureSkipVerify: true}.BuildClient()
	require.NoError(t, err)
	require.NotNil(t, cfg)
	assert.Equal(t, "peer", cfg.ServerName)
	assert.True(t, cfg.InsecureSkipVerify)
	assert.Empty(t, cfg.Certificates)
	assert.Nil(t, cfg.RootCAs)
}

func TestTLSConfig_Build_MissingCert(t *testing.T) {
	_, err := TLSConfig{Enabled: true, CertFile: "/does/not/exist.pem", KeyFile: "/nope.key"}.BuildClient()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "tls: failed to load key pair")
}

func TestTLSConfig_Build_MissingCAFile(t *testing.T) {
	_, err := TLSConfig{Enabled: true, CAFile: "/does/not/exist-ca.pem"}.BuildClient()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "tls: failed to read CA file")
}

func TestTLSConfig_Build_BadCAContent(t *testing.T) {
	dir := t.TempDir()
	caPath := filepath.Join(dir, "ca.pem")
	require.NoError(t, os.WriteFile(caPath, []byte("not a certificate"), 0o600))

	_, err := TLSConfig{Enabled: true, CAFile: caPath}.BuildClient()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "no certificates found in CA file")
}

func TestTLSConfig_Build_ValidKeyPairAndCA(t *testing.T) {
	dir := t.TempDir()
	certPath, keyPath := writeSelfSignedPair(t, dir)

	cfg, err := TLSConfig{Enabled: true, CertFile: certPath, KeyFile: keyPath, CAFile: certPath}.BuildClient()
	require.NoError(t, err)
	require.NotNil(t, cfg)
	assert.Len(t, cfg.Certificates, 1)
	assert.NotNil(t, cfg.RootCAs)
}

// TestTLSConfig_BuildServer covers the server-side semantics: CAFile becomes
// ClientCAs + RequireAndVerifyClientCert (mTLS), and the client-only knobs
// ServerName / InsecureSkipVerify are ignored.
func TestTLSConfig_BuildServer(t *testing.T) {
	// Disabled: same (nil, nil) contract as Build.
	cfg, err := TLSConfig{Enabled: false}.BuildServer()
	require.NoError(t, err)
	assert.Nil(t, cfg)

	dir := t.TempDir()
	certPath, keyPath := writeSelfSignedPair(t, dir)

	// No CAFile: one-way TLS, no client-cert requirement.
	cfg, err = TLSConfig{Enabled: true, CertFile: certPath, KeyFile: keyPath,
		ServerName: "ignored", InsecureSkipVerify: true}.BuildServer()
	require.NoError(t, err)
	require.NotNil(t, cfg)
	assert.Len(t, cfg.Certificates, 1)
	assert.Nil(t, cfg.ClientCAs)
	assert.Empty(t, cfg.ServerName)
	assert.False(t, cfg.InsecureSkipVerify)

	// CAFile present: client CAs loaded and mTLS required.
	cfg, err = TLSConfig{Enabled: true, CertFile: certPath, KeyFile: keyPath, CAFile: certPath}.BuildServer()
	require.NoError(t, err)
	assert.NotNil(t, cfg.ClientCAs)
	assert.Equal(t, tls.RequireAndVerifyClientCert, cfg.ClientAuth)
}

// writeSelfSignedPair writes a self-signed cert/key pair and returns their
// paths. The cert doubles as a valid CA bundle for the CAFile test.
func writeSelfSignedPair(t *testing.T, dir string) (certPath, keyPath string) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "test"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		IsCA:         true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	require.NoError(t, err)

	certPath = filepath.Join(dir, "cert.pem")
	keyPath = filepath.Join(dir, "key.pem")
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
	require.NoError(t, os.WriteFile(certPath, certPEM, 0o600))
	require.NoError(t, os.WriteFile(keyPath, keyPEM, 0o600))
	return certPath, keyPath
}

func TestTLSConfig_Build_HalfKeyPair(t *testing.T) {
	// cert-file without key-file, on both build paths.
	_, err := TLSConfig{Enabled: true, CertFile: "/cert.pem"}.BuildClient()
	assert.Contains(t, err.Error(), "cert-file is set but key-file is empty")
	_, err = TLSConfig{Enabled: true, CertFile: "/cert.pem"}.BuildServer()
	assert.Contains(t, err.Error(), "cert-file is set but key-file is empty")

	// key-file without cert-file.
	_, err = TLSConfig{Enabled: true, KeyFile: "/key.pem"}.BuildClient()
	assert.Contains(t, err.Error(), "key-file is set but cert-file is empty")
}

func TestTLSConfig_BuildServer_RequiresKeyPair(t *testing.T) {
	_, err := TLSConfig{Enabled: true}.BuildServer()
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "server TLS requires cert-file and key-file")
}

func TestTLSConfig_BuildClientTransport(t *testing.T) {
	// Disabled TLS returns (nil, nil) so the caller keeps the default transport.
	tr, err := TLSConfig{Enabled: false}.BuildClientTransport()
	assert.NoError(t, err)
	assert.Nil(t, tr)

	// Enabled TLS returns a clone of the default transport with the built
	// *tls.Config applied; the shared default transport is left untouched.
	defaultTr := http.DefaultTransport.(*http.Transport)
	defaultCfg := defaultTr.TLSClientConfig
	tr, err = TLSConfig{Enabled: true, ServerName: "peer", InsecureSkipVerify: true}.BuildClientTransport()
	require.NoError(t, err)
	transport, ok := tr.(*http.Transport)
	require.True(t, ok)
	require.NotNil(t, transport.TLSClientConfig)
	assert.Equal(t, "peer", transport.TLSClientConfig.ServerName)
	assert.True(t, transport.TLSClientConfig.InsecureSkipVerify)
	assert.True(t, transport != defaultTr)
	assert.True(t, defaultTr.TLSClientConfig == defaultCfg)

	// Build errors surface as before.
	_, err = TLSConfig{Enabled: true, CertFile: "/cert.pem"}.BuildClientTransport()
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "cert-file is set but key-file is empty")
}
