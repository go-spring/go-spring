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
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"go-spring.org/cloud/security"
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/testing/assert"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
)

// TestNewInstance checks the returned instance: the configured address and a
// working native server that accepts a registered service.
func TestNewInstance(t *testing.T) {
	instance, err := NewInstance(newTestConfig("127.0.0.1:0"))
	assert.That(t, err).Nil()
	assert.String(t, instance.Addr).Equal("127.0.0.1:0")
	assert.That(t, instance.GRPC).NotNil()
	healthpb.RegisterHealthServer(instance.GRPC, health.NewServer())
	_, ok := instance.GRPC.GetServiceInfo()["grpc.health.v1.Health"]
	assert.That(t, ok).True()
}

// TestNewInstanceTLSMisconfigured checks that invalid TLS settings fail
// construction.
func TestNewInstanceTLSMisconfigured(t *testing.T) {
	cfg := newTestConfig("127.0.0.1:0")
	cfg.TLS.Enabled = true
	_, err := NewInstance(cfg)
	assert.Error(t, err).Matches("grpc: build TLS")
}

// TestServerStarterRunStop checks that Run serves a registered service to a
// real client and that Stop returns Run to nil.
func TestServerStarterRunStop(t *testing.T) {
	addr := freeAddr(t)
	instance, err := NewInstance(newTestConfig(addr))
	assert.That(t, err).Nil()
	hs := health.NewServer()
	healthpb.RegisterHealthServer(instance.GRPC, hs)
	hs.SetServingStatus("", healthpb.HealthCheckResponse_SERVING)
	server := NewServerStarter("test", instance)

	ctx := context.Background()
	done := make(chan error, 1)
	go func() { done <- server.Run(ctx, firedSignal{}) }()
	var stopOnce sync.Once
	stop := func() { stopOnce.Do(func() { _ = server.Stop(context.Background()) }) }
	defer stop()

	waitListening(t, addr)

	conn, err := grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	assert.That(t, err).Nil()
	defer conn.Close()
	resp, err := healthpb.NewHealthClient(conn).Check(ctx, &healthpb.HealthCheckRequest{})
	assert.That(t, err).Nil()
	assert.Number(t, resp.Status).Equal(healthpb.HealthCheckResponse_SERVING)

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
// certificate: a client without one cannot complete an RPC, and a client
// presenting the trusted certificate gets SERVING.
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
	hs := health.NewServer()
	healthpb.RegisterHealthServer(instance.GRPC, hs)
	hs.SetServingStatus("", healthpb.HealthCheckResponse_SERVING)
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

	// Without a client certificate the TLS handshake fails.
	noCert, err := grpc.NewClient(addr, grpc.WithTransportCredentials(credentials.NewTLS(&tls.Config{
		RootCAs:    pool,
		ServerName: "127.0.0.1",
	})))
	assert.That(t, err).Nil()
	defer noCert.Close()
	_, err = healthpb.NewHealthClient(noCert).Check(ctx, &healthpb.HealthCheckRequest{})
	assert.That(t, err).NotNil()

	// With the trusted client certificate the RPC succeeds.
	withCert, err := grpc.NewClient(addr, grpc.WithTransportCredentials(credentials.NewTLS(&tls.Config{
		RootCAs:      pool,
		ServerName:   "127.0.0.1",
		Certificates: []tls.Certificate{pair},
	})))
	assert.That(t, err).Nil()
	defer withCert.Close()
	resp, err := healthpb.NewHealthClient(withCert).Check(ctx, &healthpb.HealthCheckRequest{})
	assert.That(t, err).Nil()
	assert.Number(t, resp.Status).Equal(healthpb.HealthCheckResponse_SERVING)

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
			t.Fatalf("grpc server never listened on %s", addr)
		}
		time.Sleep(50 * time.Millisecond)
	}
}
