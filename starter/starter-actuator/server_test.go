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

package StarterActuator

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"go-spring.org/cloud/actuator/health"
	"go-spring.org/cloud/security"
	"go-spring.org/stdlib/testing/assert"
)

// --- health DEGRADED aggregation -------------------------------------------

func TestReadiness_NonCriticalDownIsDegraded(t *testing.T) {
	cache := &health.Indicator{Name: "redis:cache", Probe: func(context.Context) error { return errors.New("connection refused") }, Optional: true}
	rec := doReadiness(readyServer(cache))

	// A tolerable dependency failing lowers the verdict to DEGRADED but keeps
	// 200: the pod stays in rotation and the failure stays observable.
	assert.Number(t, rec.Code).Equal(http.StatusOK)
	assert.String(t, rec.Body.String()).Contains(`"DEGRADED"`)
	assert.String(t, rec.Body.String()).Contains(`"redis:cache"`)
}

func TestReadiness_CriticalDownDominatesDegraded(t *testing.T) {
	// One non-critical AND one critical failure: DOWN wins — any critical
	// failure takes the pod out of rotation regardless of degraded extras.
	cache := &health.Indicator{Name: "redis:cache", Probe: func(context.Context) error { return errors.New("connection refused") }, Optional: true}
	db := &health.Indicator{Name: "mysql:orders", Probe: func(context.Context) error { return errors.New("dial timeout") }, Optional: false}
	rec := doReadiness(readyServer(cache, db))

	assert.Number(t, rec.Code).Equal(http.StatusServiceUnavailable)
	assert.String(t, rec.Body.String()).Contains(`"DOWN"`)
	assert.String(t, rec.Body.String()).Contains(`"redis:cache"`)
}

func TestStartup_NonCriticalDownIsDegraded(t *testing.T) {
	cache := &health.Indicator{Name: "redis:cache", Probe: func(context.Context) error { return errors.New("connection refused") }, Optional: true}
	s := readyServer(cache)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/startupz", nil)
	s.handleStartup(rec, req)

	assert.Number(t, rec.Code).Equal(http.StatusOK)
	assert.String(t, rec.Body.String()).Contains(`"DEGRADED"`)
}

// --- endpoint registration ---------------------------------------------------

func TestEndpoints_UnconditionalRegistration(t *testing.T) {
	// Contributed endpoints register unconditionally: contributing the bean
	// means exposing the endpoint, and the probes are always there.
	s := &Server{cfg: Config{Address: "127.0.0.1:0"}}
	h := s.buildHandler(context.Background())

	for _, path := range []string{"/healthz", "/readyz", "/startupz", "/info"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		assert.Number(t, rec.Code).NotEqual(http.StatusNotFound)
	}
}

// --- authentication guard ---------------------------------------------------

func TestAuth_BearerToken(t *testing.T) {
	s := &Server{cfg: Config{Token: "s3cret", Address: "127.0.0.1:9370"}}
	h := s.buildHandler(context.Background())

	// No header / wrong token -> 401.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	assert.Number(t, rec.Code).Equal(http.StatusUnauthorized)

	rec = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	req.Header.Set("Authorization", "Bearer wrong")
	h.ServeHTTP(rec, req)
	assert.Number(t, rec.Code).Equal(http.StatusUnauthorized)

	// Correct bearer -> 200 (probe endpoints stay open for K8s once authed).
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/healthz", nil)
	req.Header.Set("Authorization", "Bearer s3cret")
	h.ServeHTTP(rec, req)
	assert.Number(t, rec.Code).Equal(http.StatusOK)
}

func TestAuth_Basic(t *testing.T) {
	s := &Server{cfg: Config{Username: "admin", Password: "pw", Address: "127.0.0.1:9370"}}
	h := s.buildHandler(context.Background())

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/info", nil))
	assert.Number(t, rec.Code).Equal(http.StatusUnauthorized)
	assert.String(t, rec.Header().Get("WWW-Authenticate")).Contains("Basic")

	rec = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/info", nil)
	req.SetBasicAuth("admin", "pw")
	h.ServeHTTP(rec, req)
	assert.Number(t, rec.Code).Equal(http.StatusOK)
}

func TestAuth_DisabledByDefault(t *testing.T) {
	// No credentials configured: the guard is a no-op and loopback serving
	// needs no header.
	s := &Server{cfg: Config{Address: "127.0.0.1:9370"}}
	h := s.buildHandler(context.Background())
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	assert.Number(t, rec.Code).Equal(http.StatusOK)
}

// --- TLS listener -----------------------------------------------------------

type firedSignal struct{}

func (firedSignal) TriggerAndWait() <-chan struct{} {
	ch := make(chan struct{})
	close(ch)
	return ch
}

// TestRunServesOverTLS verifies the shared tls block wraps the management
// listener in TLS.
func TestRunServesOverTLS(t *testing.T) {
	certPath, keyPath := writeSelfSignedPair(t, t.TempDir())
	addr := freeAddr(t)
	s := NewServer(Config{
		Address: addr,
		TLS:     security.TLSConfig{Enabled: true, CertFile: certPath, KeyFile: keyPath},
	}, nil, nil)

	done := make(chan error, 1)
	go func() { done <- s.Run(context.Background(), firedSignal{}) }()

	caPEM, err := os.ReadFile(certPath)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(caPEM) {
		t.Fatal("failed to load test CA")
	}
	hc := &http.Client{
		Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool}},
		Timeout:   5 * time.Second,
	}
	var resp *http.Response
	for i := 0; i < 100; i++ {
		resp, err = hc.Get("https://" + addr + "/healthz")
		if err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err != nil {
		t.Fatalf("GET /healthz over TLS: %v", err)
	}
	_ = resp.Body.Close()
	assert.Number(t, resp.StatusCode).Equal(http.StatusOK)

	assert.Error(t, s.Stop(context.Background())).Nil()
	select {
	case err := <-done:
		assert.Error(t, err).Nil()
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not return after Stop")
	}
}

// TestRunRejectsIncompleteTLS verifies an enabled tls block without a cert
// pair fails startup instead of listening without TLS.
func TestRunRejectsIncompleteTLS(t *testing.T) {
	s := NewServer(Config{Address: "127.0.0.1:0", TLS: security.TLSConfig{Enabled: true}}, nil, nil)
	err := s.Run(context.Background(), firedSignal{})
	if err == nil || !strings.Contains(err.Error(), "actuator: tls") {
		t.Fatalf("want actuator: tls error, got %v", err)
	}
}

// freeAddr reserves and releases a loopback port so the server can be
// addressed before Run binds it.
func freeAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	return addr
}

// writeSelfSignedPair writes a self-signed cert/key pair valid for 127.0.0.1.
func writeSelfSignedPair(t *testing.T, dir string) (certPath, keyPath string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "127.0.0.1"},
		IPAddresses:           []net.IP{net.ParseIP("127.0.0.1")},
		DNSNames:              []string{"127.0.0.1", "localhost"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth},
		IsCA:                  true,
		BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	certPath = filepath.Join(dir, "cert.pem")
	keyPath = filepath.Join(dir, "key.pem")
	if err := os.WriteFile(certPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyPath, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}), 0o600); err != nil {
		t.Fatal(err)
	}
	return certPath, keyPath
}
