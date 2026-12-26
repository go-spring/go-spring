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

package StarterHTTPServer

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"go-spring.org/cloud/security"
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/testing/assert"
)

// TestNewInstance checks the returned instance: the configured address, no
// TLS unless enabled, and a working mux.
func TestNewInstance(t *testing.T) {
	instance, err := NewInstance(newTestConfig("127.0.0.1:0"))
	assert.That(t, err).Nil()
	assert.String(t, instance.HTTPServer.Addr).Equal("127.0.0.1:0")
	assert.That(t, instance.TLSConfig).Nil()
	instance.ServeMux.HandleFunc("/ping", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("pong")) })
	w := httptest.NewRecorder()
	instance.HTTPServer.Handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/ping", nil))
	assert.String(t, w.Body.String()).Equal("pong")
}

// TestNewInstanceTLSMisconfigured checks that invalid TLS settings fail
// construction.
func TestNewInstanceTLSMisconfigured(t *testing.T) {
	cfg := newTestConfig("127.0.0.1:0")
	cfg.TLS.Enabled = true
	_, err := NewInstance(cfg)
	assert.Error(t, err).Matches("http: build TLS")
}

// TestServerStarterRunStop checks that Run serves until Stop returns it to nil.
func TestServerStarterRunStop(t *testing.T) {
	addr := freeAddr(t)
	instance, err := NewInstance(newTestConfig(addr))
	assert.That(t, err).Nil()
	server := NewServerStarter("test", instance)

	ctx := context.Background()
	done := make(chan error, 1)
	go func() { done <- server.Run(ctx, firedSignal{}) }()
	var stopOnce sync.Once
	stop := func() { stopOnce.Do(func() { _ = server.Stop(context.Background()) }) }
	defer stop()

	waitListening(t, addr)

	select {
	case err := <-done:
		t.Fatalf("Run returned before Stop: %v", err)
	case <-time.After(200 * time.Millisecond):
	}

	stop()
	select {
	case err := <-done:
		assert.That(t, err).Nil()
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not return after Stop")
	}
}

// TestServerStarterMTLS checks that ca-file requires and verifies a client
// certificate, while a client presenting the trusted certificate gets a 200.
func TestServerStarterMTLS(t *testing.T) {
	dir := t.TempDir()
	certPath, keyPath := writeTLSPair(t, dir)
	addr := freeAddr(t)

	cfg := newTestConfig(addr)
	cfg.TLS = security.TLSConfig{
		Enabled:  true,
		CertFile: certPath,
		KeyFile:  keyPath,
		CAFile:   certPath, // the self-signed cert doubles as its own CA
	}
	instance, err := NewInstance(cfg)
	assert.That(t, err).Nil()
	instance.ServeMux.HandleFunc("/ping", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("pong")) })
	server := NewServerStarter("mtls", instance)

	ctx := context.Background()
	done := make(chan error, 1)
	go func() { done <- server.Run(ctx, firedSignal{}) }()
	var stopOnce sync.Once
	stop := func() { stopOnce.Do(func() { _ = server.Stop(context.Background()) }) }
	defer stop()

	caPEM, err := os.ReadFile(certPath)
	assert.That(t, err).Nil()
	pool := x509.NewCertPool()
	assert.That(t, pool.AppendCertsFromPEM(caPEM)).True()
	pair, err := tls.LoadX509KeyPair(certPath, keyPath)
	assert.That(t, err).Nil()

	waitListening(t, addr)

	// Without a client certificate the mTLS handshake fails.
	noCert := &http.Client{
		Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool, ServerName: "127.0.0.1"}},
		Timeout:   5 * time.Second,
	}
	_, err = noCert.Get("https://" + addr + "/ping")
	assert.That(t, err).NotNil()

	// With the trusted client certificate the request succeeds.
	withCert := &http.Client{
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{
				RootCAs:      pool,
				ServerName:   "127.0.0.1",
				Certificates: []tls.Certificate{pair},
			},
		},
		Timeout: 5 * time.Second,
	}
	resp, err := withCert.Get("https://" + addr + "/ping")
	assert.That(t, err).Nil()
	defer resp.Body.Close()
	assert.That(t, resp.StatusCode).Equal(http.StatusOK)

	stop()
	select {
	case err := <-done:
		assert.That(t, err).Nil()
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not return after Stop")
	}
}

// firedSignal is a gs.ReadySignal that fires immediately so Run does not block
// waiting for the container's readiness barrier.
type firedSignal struct{}

var _ gs.ReadySignal = firedSignal{}

func (firedSignal) TriggerAndWait() <-chan struct{} {
	ch := make(chan struct{})
	close(ch)
	return ch
}

// writeTLSPair writes a self-signed RSA cert/key pair for TLS tests.
func writeTLSPair(t *testing.T, dir string) (certPath, keyPath string) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	assert.That(t, err).Nil()
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "127.0.0.1"},
		IPAddresses:           []net.IP{net.ParseIP("127.0.0.1")},
		DNSNames:              []string{"127.0.0.1", "localhost"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth},
		IsCA:                  true,
		BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	assert.That(t, err).Nil()

	certPath = filepath.Join(dir, "cert.pem")
	keyPath = filepath.Join(dir, "key.pem")
	assert.That(t, os.WriteFile(certPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600)).Nil()
	assert.That(t, os.WriteFile(keyPath, pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)}), 0o600)).Nil()
	return certPath, keyPath
}

// freeAddr asks the kernel for a port that is free right now.
func freeAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	assert.That(t, err).Nil()
	addr := ln.Addr().String()
	assert.That(t, ln.Close()).Nil()
	return addr
}

// waitListening blocks until addr accepts a TCP connection; Run binds the
// listener before it waits for the readiness signal, so this is how a test
// knows the server is up without touching ServerStarter internals.
func waitListening(t *testing.T, addr string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		conn, err := net.DialTimeout("tcp", addr, 200*time.Millisecond)
		if err == nil {
			_ = conn.Close()
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("http server never listened on %s", addr)
		}
		time.Sleep(50 * time.Millisecond)
	}
}
