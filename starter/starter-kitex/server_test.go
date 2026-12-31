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
package StarterKitex

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/cloudwego/kitex/client"
	"github.com/cloudwego/kitex/client/genericclient"
	"github.com/cloudwego/kitex/pkg/generic"
	"github.com/cloudwego/kitex/server"
	"go-spring.org/cloud/security"
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/testing/assert"
)

// firedSignal is a gs.ReadySignal that fires immediately so Run does not block
// waiting for the container's readiness barrier.
type firedSignal struct{}

func (firedSignal) TriggerAndWait() <-chan struct{} {
	ch := make(chan struct{})
	close(ch)
	return ch
}

var _ gs.ReadySignal = firedSignal{}

// freeAddr grabs an ephemeral port the server can bind.
func freeAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	assert.That(t, err).Nil()
	addr := ln.Addr().String()
	assert.That(t, ln.Close()).Nil()
	return addr
}

// waitListening blocks until addr accepts a TCP connection; Kitex binds its
// listener inside Run, so this is how a test knows the server is up.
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
			t.Fatalf("kitex server never listened on %s", addr)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// newGeneric builds the generic codec over testdata/echo.thrift, so the tests
// need no generated code.
func newGeneric(t *testing.T) generic.Generic {
	t.Helper()
	p, err := generic.NewThriftFileProvider("echo.thrift", "testdata")
	assert.That(t, err).Nil()
	g, err := generic.JSONThriftGeneric(p)
	assert.That(t, err).Nil()
	return g
}

// echoService is a generic (IDL-driven) handler: the request arrives as a
// JSON string and the response is returned the same way.
type echoService struct{}

func (echoService) GenericCall(ctx context.Context, method string, request any) (any, error) {
	return request, nil
}

// TestNewInstance checks the returned instance: the configured address, a
// working native server, and the extra options applied — a generic service
// registers on it.
func TestNewInstance(t *testing.T) {
	instance, err := NewInstance(Config{Addr: "127.0.0.1:0", Name: "echo"}, server.WithGeneric(newGeneric(t)))
	assert.That(t, err).Nil()
	assert.That(t, instance.Server).NotNil()
	assert.String(t, instance.Addr).Equal("127.0.0.1:0")

	g := newGeneric(t)
	assert.That(t, instance.Server.RegisterService(generic.ServiceInfoWithGeneric(g), &echoService{})).Nil()
}

// TestNewInstanceBadAddr: an unresolvable Addr fails at construction.
func TestNewInstanceBadAddr(t *testing.T) {
	_, err := NewInstance(Config{Addr: "bad addr"})
	assert.Error(t, err).Matches("kitex: resolve addr")
}

// TestServerStarterRunStop drives the lifecycle on a real ephemeral port with
// a real kitex client. Both sides are generic over testdata/echo.thrift: the
// Server bean's shape — NewInstance with a native option, then the handler
// registered on Instance.Server — is assembled by hand, the client
// round-trips an Echo call, and Stop makes Run return nil.
func TestServerStarterRunStop(t *testing.T) {
	g := newGeneric(t)
	addr := freeAddr(t)
	instance, err := NewInstance(Config{Addr: addr, Name: "echo"}, server.WithGeneric(g))
	assert.That(t, err).Nil()
	assert.That(t, instance.Server.RegisterService(generic.ServiceInfoWithGeneric(g), &echoService{})).Nil()
	svr := NewServerStarter("kitex", instance)

	ctx := context.Background()
	done := make(chan error, 1)
	go func() { done <- svr.Run(ctx, firedSignal{}) }()
	var stopOnce sync.Once
	stop := func() { stopOnce.Do(func() { _ = svr.Stop(context.Background()) }) }
	defer stop()

	waitListening(t, addr)

	cli, err := genericclient.NewClient("echo", g, client.WithHostPorts(addr))
	assert.That(t, err).Nil()
	callCtx, cancelCall := context.WithTimeout(ctx, 5*time.Second)
	defer cancelCall()
	resp, err := cli.GenericCall(callCtx, "Echo", `{"message":"hello"}`)
	assert.That(t, err).Nil()
	assert.String(t, resp.(string)).Equal(`{"message":"hello"}`)

	stop()
	select {
	case err := <-done:
		assert.That(t, err).Nil()
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not return after Stop")
	}
}

// writeTestKeyPair writes the httptest server's certificate and key as PEM
// files into dir and returns their paths plus the certificate PEM.
func writeTestKeyPair(t *testing.T, dir string) (certFile, keyFile string, certPEM []byte) {
	t.Helper()
	srv := httptest.NewTLSServer(http.NotFoundHandler())
	t.Cleanup(srv.Close)
	cert := srv.TLS.Certificates[0]
	keyDER, err := x509.MarshalPKCS8PrivateKey(cert.PrivateKey)
	assert.That(t, err).Nil()
	certPEM = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Certificate[0]})
	certFile = filepath.Join(dir, "server.crt")
	keyFile = filepath.Join(dir, "server.key")
	assert.Error(t, os.WriteFile(certFile, certPEM, 0o600)).Nil()
	assert.Error(t, os.WriteFile(keyFile, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER}), 0o600)).Nil()
	return certFile, keyFile, certPEM
}

// TestNewInstanceTLS builds an instance with the tls block on and, while it
// serves, completes a TLS handshake against it: a client that trusts the
// block's certificate gets through, one that trusts nothing is refused. The
// listener is bound at construction, so Addr carries the resolved :0 port
// before Run is ever called. The handshake alone is the proof that kitex
// accepted the TLS listener through gonet; the Thrift conversation above it
// is examples/tls's business.
func TestNewInstanceTLS(t *testing.T) {
	certFile, keyFile, certPEM := writeTestKeyPair(t, t.TempDir())
	g := newGeneric(t)
	instance, err := NewInstance(Config{
		Addr: "127.0.0.1:0",
		TLS:  security.TLSConfig{Enabled: true, CertFile: certFile, KeyFile: keyFile},
	}, server.WithGeneric(g))
	assert.Error(t, err).Nil()
	assert.That(t, instance.Addr).NotEqual("127.0.0.1:0")
	assert.That(t, instance.Server.RegisterService(generic.ServiceInfoWithGeneric(g), &echoService{})).Nil()

	svr := NewServerStarter("kitex", instance)
	done := make(chan error, 1)
	go func() { done <- svr.Run(context.Background(), firedSignal{}) }()
	var stopOnce sync.Once
	stop := func() { stopOnce.Do(func() { _ = svr.Stop(context.Background()) }) }
	defer stop()

	pool := x509.NewCertPool()
	assert.That(t, pool.AppendCertsFromPEM(certPEM)).True()
	dial := func(cfg *tls.Config) (*tls.Conn, error) {
		var conn *tls.Conn
		var err error
		deadline := time.Now().Add(10 * time.Second)
		for {
			conn, err = tls.DialWithDialer(&net.Dialer{Timeout: time.Second}, "tcp", instance.Addr, cfg)
			if err == nil || time.Now().After(deadline) {
				return conn, err
			}
			time.Sleep(50 * time.Millisecond)
		}
	}

	conn, err := dial(&tls.Config{RootCAs: pool})
	assert.Error(t, err).Nil()
	if conn != nil {
		assert.That(t, conn.ConnectionState().HandshakeComplete).True()
		_ = conn.Close()
	}

	// Nothing trusted: the client refuses the server's certificate.
	_, err = tls.DialWithDialer(&net.Dialer{Timeout: time.Second}, "tcp", instance.Addr, &tls.Config{})
	assert.Error(t, err).NotNil()

	stop()
	select {
	case err := <-done:
		assert.That(t, err).Nil()
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not return after Stop")
	}
}

// TestNewInstanceTLSBadPair: a tls block whose pair cannot be loaded fails at
// construction, as does an address that cannot be bound.
func TestNewInstanceTLSBadPair(t *testing.T) {
	_, err := NewInstance(Config{Addr: "127.0.0.1:0", TLS: security.TLSConfig{Enabled: true}})
	assert.Error(t, err).Matches("kitex: build tls")

	_, err = NewInstance(Config{Addr: "127.0.0.1:0", TLS: security.TLSConfig{
		Enabled: true, CertFile: filepath.Join(t.TempDir(), "missing.crt"), KeyFile: "missing.key",
	}})
	assert.Error(t, err).Matches("kitex: build tls")

	// The port is bound at construction: an occupied one fails here, not at Run.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	assert.That(t, err).Nil()
	defer func() { _ = ln.Close() }()
	certFile, keyFile, _ := writeTestKeyPair(t, t.TempDir())
	_, err = NewInstance(Config{Addr: ln.Addr().String(), TLS: security.TLSConfig{
		Enabled: true, CertFile: certFile, KeyFile: keyFile,
	}})
	assert.Error(t, err).Matches("kitex: listen tls on")
}
