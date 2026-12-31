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

package StarterGoZeroZRPC

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/cloud/security"
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/testing/assert"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
)

// firedSignal is a gs.ReadySignal that fires immediately so Run does not block
// waiting for the container's readiness barrier.
type firedSignal struct{}

var _ gs.ReadySignal = firedSignal{}

func (firedSignal) TriggerAndWait() <-chan struct{} {
	ch := make(chan struct{})
	close(ch)
	return ch
}

// freeAddr grabs an ephemeral port the server can bind.
func freeAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	assert.That(t, err).Nil()
	addr := ln.Addr().String()
	_ = ln.Close()
	return addr
}

// waitTCP polls until addr accepts TCP connections.
func waitTCP(t *testing.T, addr string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		conn, err := net.DialTimeout("tcp", addr, 100*time.Millisecond)
		if err == nil {
			_ = conn.Close()
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("go-zero zrpc server never listened on %s: %v", addr, err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// dialHealth dials addr and returns a native health client.
func dialHealth(t *testing.T, addr string) healthpb.HealthClient {
	t.Helper()
	conn, err := grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	assert.That(t, err).Nil()
	t.Cleanup(func() { _ = conn.Close() })
	return healthpb.NewHealthClient(conn)
}

// TestNewInstance checks the returned instance: the native server, the
// configured address and the effective name. Without a name the service is
// called "go-zero".
func TestNewInstance(t *testing.T) {
	instance, err := NewInstance(Config{Addr: "127.0.0.1:8081", Name: "test"}, nil, nil)
	assert.That(t, err).Nil()
	assert.That(t, instance.RPC).NotNil()
	assert.String(t, instance.Name).Equal("test")
	assert.String(t, instance.Addr).Equal("127.0.0.1:8081")
	assert.That(t, instance.regDone).NotNil()

	instance, err = NewInstance(Config{Addr: ":8081"}, nil, nil)
	assert.That(t, err).Nil()
	assert.String(t, instance.Name).Equal("go-zero")
}

// TestNewInstanceBadAddr checks that an address that is not host:port fails at
// construction.
func TestNewInstanceBadAddr(t *testing.T) {
	_, err := NewInstance(Config{Addr: "127.0.0.1:http"}, nil, nil)
	assert.Error(t, err).Matches("go-zero zrpc: invalid port")
}

// TestServerStarterRunStop drives the lifecycle on a real ephemeral port: the
// standard assembly with a ServiceRegistrar the way a Server bean hands one, a
// real grpc client checking the native health service, then Stop making Run
// return nil. The ServiceRegistrar is handed the effective native service name.
func TestServerStarterRunStop(t *testing.T) {
	addr := freeAddr(t)
	var gotName atomic.Value
	// zrpc's native default (Health: true) registers grpc_health_v1 itself, so
	// the ServiceRegistrar only needs to report the name it was handed.
	instance, err := NewInstance(Config{Addr: addr, Name: "test"}, nil, func(name string, _ *grpc.Server) error {
		gotName.Store(name)
		return nil
	})
	assert.That(t, err).Nil()
	assert.String(t, instance.Name).Equal("test")
	server := NewServerStarter("go-zero-zrpc", instance)

	ctx := context.Background()
	done := make(chan error, 1)
	go func() { done <- server.Run(ctx, firedSignal{}) }()

	// go-zero binds inside Start; grpc dials lazily and retries, so the first
	// call simply waits for the listener to come up.
	callCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	resp, err := dialHealth(t, addr).Check(callCtx, &healthpb.HealthCheckRequest{})
	assert.That(t, err).Nil()
	assert.Number(t, resp.Status).Equal(healthpb.HealthCheckResponse_SERVING)
	// zrpc runs the register callback inside Start, so the name arrives then.
	assert.String(t, gotName.Load().(string)).Equal("test")

	select {
	case err := <-done:
		t.Fatalf("Run returned before Stop: %v", err)
	case <-time.After(200 * time.Millisecond):
	}

	assert.That(t, server.Stop(context.Background())).Nil()
	select {
	case err := <-done:
		assert.That(t, err).Nil()
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not return after Stop")
	}
}

// TestServiceRegistrarError checks that zrpc runs its register callback inside
// Start, when the *grpc.Server exists, so a ServiceRegistrar error cannot fail
// NewInstance; Run reports it as a start failure instead.
func TestServiceRegistrarError(t *testing.T) {
	instance, err := NewInstance(Config{Addr: freeAddr(t)}, nil, func(string, *grpc.Server) error {
		return errors.New("boom")
	})
	assert.That(t, err).Nil()
	server := NewServerStarter("go-zero-zrpc", instance)

	done := make(chan error, 1)
	go func() { done <- server.Run(context.Background(), firedSignal{}) }()
	defer func() { _ = server.Stop(context.Background()) }()

	select {
	case err := <-done:
		assert.Error(t, err).Matches("go-zero zrpc: register services on server")
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not report the registration error")
	}
	// Start continues to Serve even when the ServiceRegistrar failed; wait for
	// the listener so Stop, and its process-wide shutdown, cannot race the
	// server's own shutdown-listener registration.
	waitTCP(t, instance.Addr)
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

// TestNewInstanceTLS drives the lifecycle with the tls block on, on a real
// ephemeral port (Addr rejects port 0), and completes a TLS handshake against
// the serving server: a client that trusts the block's certificate gets
// through, one that trusts nothing is refused — so the server presents the
// block's pair. The handshake alone is the proof; the gRPC conversation above
// it is examples/tls's business.
func TestNewInstanceTLS(t *testing.T) {
	certFile, keyFile, certPEM := writeTestKeyPair(t, t.TempDir())
	addr := freeAddr(t)
	instance, err := NewInstance(Config{
		Addr: addr, Name: "test",
		TLS: security.TLSConfig{Enabled: true, CertFile: certFile, KeyFile: keyFile},
	}, nil, nil)
	assert.Error(t, err).Nil()
	assert.String(t, instance.Addr).Equal(addr)
	server := NewServerStarter("go-zero-zrpc", instance)

	done := make(chan error, 1)
	go func() { done <- server.Run(context.Background(), firedSignal{}) }()
	var stopOnce sync.Once
	stop := func() { stopOnce.Do(func() { _ = server.Stop(context.Background()) }) }
	defer stop()

	// go-zero binds inside Start; keep dialing until the listener is up.
	pool := x509.NewCertPool()
	assert.That(t, pool.AppendCertsFromPEM(certPEM)).True()
	var conn *tls.Conn
	deadline := time.Now().Add(10 * time.Second)
	for {
		conn, err = tls.DialWithDialer(&net.Dialer{Timeout: time.Second}, "tcp", addr, &tls.Config{RootCAs: pool})
		if err == nil || time.Now().After(deadline) {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	assert.Error(t, err).Nil()
	if conn != nil {
		assert.That(t, conn.ConnectionState().HandshakeComplete).True()
		_ = conn.Close()
	}

	// Nothing trusted: the client refuses the server's certificate.
	_, err = tls.DialWithDialer(&net.Dialer{Timeout: time.Second}, "tcp", addr, &tls.Config{})
	assert.Error(t, err).NotNil()

	stop()
	select {
	case err := <-done:
		assert.That(t, err).Nil()
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not return after Stop")
	}
}

// TestNewInstanceTLSBadPair: a tls block whose pair is missing or unreadable
// fails at construction.
func TestNewInstanceTLSBadPair(t *testing.T) {
	_, err := NewInstance(Config{Addr: "127.0.0.1:8081", TLS: security.TLSConfig{Enabled: true}}, nil, nil)
	assert.Error(t, err).Matches("go-zero zrpc: build tls")

	_, err = NewInstance(Config{Addr: "127.0.0.1:8081", TLS: security.TLSConfig{
		Enabled: true, CertFile: filepath.Join(t.TempDir(), "missing.crt"), KeyFile: "missing.key",
	}}, nil, nil)
	assert.Error(t, err).Matches("go-zero zrpc: build tls")
}

// TestNewServer checks that the Server bean receives the family's name and
// config, that the result is a ServerStarter carrying both, and that a nil
// instance or an error from the bean is reported.
func TestNewServer(t *testing.T) {
	var gotName, gotAddr string
	bean := serverFunc(func(_ context.Context, name string, config Config, _ *inbound.Runtime) (*Instance, error) {
		gotName, gotAddr = name, config.Addr
		return &Instance{}, nil
	})
	got, err := newServer(context.Background(), Config{Addr: ":8081"}, bean, nil)
	assert.That(t, err).Nil()
	starter, ok := got.(*ServerStarter)
	assert.That(t, ok).True()
	assert.String(t, starter.name).Equal("go-zero-zrpc")
	assert.That(t, starter.instance).NotNil()
	assert.String(t, gotName).Equal("go-zero-zrpc")
	assert.String(t, gotAddr).Equal(":8081")

	nilBean := serverFunc(func(_ context.Context, _ string, _ Config, _ *inbound.Runtime) (*Instance, error) {
		return nil, nil
	})
	_, err = newServer(context.Background(), Config{Addr: ":8081"}, nilBean, nil)
	assert.Error(t, err).Matches("nil instance")

	failingBean := serverFunc(func(_ context.Context, _ string, _ Config, _ *inbound.Runtime) (*Instance, error) {
		return nil, errors.New("boom")
	})
	_, err = newServer(context.Background(), Config{Addr: ":8081"}, failingBean, nil)
	assert.Error(t, err).Matches("boom")
}

// serverFunc adapts a function to the Server interface for tests.
type serverFunc func(ctx context.Context, name string, config Config, runtime *inbound.Runtime) (*Instance, error)

func (f serverFunc) Build(ctx context.Context, name string, config Config, runtime *inbound.Runtime) (*Instance, error) {
	return f(ctx, name, config, runtime)
}

// TestServerAssembledFromServerBean checks that the application's Server bean
// is what the server is built through: here one that supplies a native option
// and a ServiceRegistrar; both run, the ServiceRegistrar once the server
// starts.
func TestServerAssembledFromServerBean(t *testing.T) {
	addr := freeAddr(t)
	var registered, built atomic.Bool
	var gotName atomic.Value
	gs.Configure(func(app gs.App) {
		app.Property("spring.go-zero-zrpc.addr", addr)
		app.Property("spring.go-zero-zrpc.name", "test")
		app.Provide(func() Server {
			return serverFunc(func(_ context.Context, _ string, c Config, _ *inbound.Runtime) (*Instance, error) {
				instance, err := NewInstance(c, nil, func(name string, _ *grpc.Server) error {
					gotName.Store(name)
					registered.Store(true)
					return nil
				}, grpc.MaxRecvMsgSize(1<<20))
				if err != nil {
					return nil, err
				}
				built.Store(true)
				return instance, nil
			})
		}).Name("go-zero-zrpc")
	}).RunTest(t, func(s *struct {
		Servers []gs.Server `autowire:"?"`
	}) {
		var got *ServerStarter
		for _, sv := range s.Servers {
			if v, ok := sv.(*ServerStarter); ok {
				got = v
			}
		}
		if got == nil {
			t.Fatal("go-zero zrpc server must exist when a Server bean is provided")
		}
		callCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, err := dialHealth(t, addr).Check(callCtx, &healthpb.HealthCheckRequest{})
		assert.That(t, err).Nil()
		assert.That(t, registered.Load()).True()
		assert.That(t, built.Load()).True()
		assert.String(t, gotName.Load().(string)).Equal("test")
	})
}
