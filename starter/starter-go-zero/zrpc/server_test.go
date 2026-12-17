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
	"errors"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/testing/assert"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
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
	_ = ln.Close()
	return addr
}

func noOptions(Config) ([]grpc.ServerOption, error) { return nil, nil }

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
			t.Fatalf("server never listened on %s: %v", addr, err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// waitServing polls the native health service. A SERVING answer proves Serve is
// running, so teardown's proc.Shutdown cannot race a server that has not
// registered its shutdown listener yet.
func waitServing(t *testing.T, addr string) {
	t.Helper()
	conn, err := grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	assert.That(t, err).Nil()
	defer conn.Close()
	deadline := time.Now().Add(5 * time.Second)
	for {
		ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		_, err = healthpb.NewHealthClient(conn).Check(ctx, &healthpb.HealthCheckRequest{})
		cancel()
		if err == nil {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("server never served health on %s: %v", addr, err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// TestServerRunStop drives the lifecycle on a real ephemeral port: the
// standard assembly with a ServiceRegistrar the way a Driver hands one, a real
// grpc client checking the native health service, then Stop making Run return
// nil. The ServiceRegistrar is handed the effective native service name.
func TestServerRunStop(t *testing.T) {
	addr := freeAddr(t)
	var gotName atomic.Value
	// zrpc's native default (Health: true) registers grpc_health_v1 itself, so
	// the ServiceRegistrar only needs to report the name it was handed.
	svr, err := NewServer(Config{Addr: addr, Name: "test"}, nil, func(name string, _ *grpc.Server) error {
		gotName.Store(name)
		return nil
	})
	assert.That(t, err).Nil()
	assert.String(t, svr.Name()).Equal("test")

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- svr.Run(ctx, firedSignal{}) }()

	// go-zero binds inside Start; grpc dials lazily and retries, so the first
	// call simply waits for the listener to come up.
	conn, err := grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	assert.That(t, err).Nil()
	defer conn.Close()
	callCtx, cancelCall := context.WithTimeout(ctx, 5*time.Second)
	defer cancelCall()
	resp, err := healthpb.NewHealthClient(conn).Check(callCtx, &healthpb.HealthCheckRequest{})
	assert.That(t, err).Nil()
	assert.Number(t, resp.Status).Equal(healthpb.HealthCheckResponse_SERVING)
	// zrpc runs the register callback inside Start, so the name arrives then.
	assert.String(t, gotName.Load().(string)).Equal("test")

	cancel()
	assert.That(t, svr.Stop(context.Background())).Nil()
	select {
	case err := <-done:
		assert.That(t, err).Nil()
	case <-time.After(5 * time.Second):
		t.Fatal("server did not stop")
	}
}

// TestDefaultDriverCreateServer: the standard assembly returns a server with
// no ServiceRegistrar — nothing of the application's runs at Start.
func TestDefaultDriverCreateServer(t *testing.T) {
	s, err := DefaultDriver{}.CreateServer(context.Background(), "go-zero-zrpc", Config{Addr: freeAddr(t), Name: "test"})
	assert.That(t, err).Nil()
	assert.That(t, s.Name()).Equal("test")
	assert.That(t, s.svr != nil).True()
}

// TestNewServerDispatch: the gs entry hands the injected Driver the Config and
// returns the Driver's server; a nil return and a Driver error are
// construction errors.
func TestNewServerDispatch(t *testing.T) {
	var gotAddr string
	d := driverFunc(func(_ context.Context, name string, c Config) (*Server, error) {
		gotAddr = c.Addr
		return &Server{}, nil
	})
	s, err := newServer(&gs.ContextProvider{Context: context.Background()}, Config{Addr: ":8000"}, d)
	assert.That(t, err).Nil()
	assert.That(t, s).NotNil()
	assert.String(t, gotAddr).Equal(":8000")

	_, err = newServer(&gs.ContextProvider{Context: context.Background()}, Config{}, driverFunc(func(context.Context, string, Config) (*Server, error) {
		return nil, nil
	}))
	assert.Error(t, err).Matches("nil server")

	_, err = newServer(&gs.ContextProvider{Context: context.Background()}, Config{}, driverFunc(func(context.Context, string, Config) (*Server, error) {
		return nil, errors.New("boom")
	}))
	assert.Error(t, err).Matches("boom")
}

// driverFunc adapts a function to the Driver interface for tests.
type driverFunc func(ctx context.Context, name string, c Config) (*Server, error)

func (f driverFunc) CreateServer(ctx context.Context, name string, c Config) (*Server, error) {
	return f(ctx, name, c)
}

// TestServiceRegistrarError: zrpc runs its register callback inside Start, when the
// *grpc.Server exists, so a ServiceRegistrar error cannot fail NewServer; Run
// reports it as a start failure instead.
func TestServiceRegistrarError(t *testing.T) {
	svr, err := NewServer(Config{Addr: freeAddr(t)}, nil, func(string, *grpc.Server) error {
		return errors.New("boom")
	})
	assert.That(t, err).Nil()

	done := make(chan error, 1)
	go func() { done <- svr.Run(context.Background(), firedSignal{}) }()
	defer func() { _ = svr.Stop(context.Background()) }()

	select {
	case err := <-done:
		assert.Error(t, err).Matches("failed to register services on the go-zero zrpc server")
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not report the registration error")
	}
	// Start continues to Serve even when the ServiceRegistrar failed; wait for the
	// listener so Stop, and its process-wide shutdown, cannot race the server's
	// own shutdown-listener registration.
	waitTCP(t, svr.addr)
}

// TestNoConfigNoBeans: a process with no go-zero-zrpc configuration gets no
// server bean, so nothing is bound and nothing fails.
func TestNoConfigNoBeans(t *testing.T) {
	err := gs.Configure(func(app gs.App) {}).Validate()
	assert.That(t, err).Nil()
}

// TestServerBeanDefaultDriver: with no Driver bean of its own the application
// gets the bundled DefaultDriver — the entry wires, and the server that comes
// up registers no service.
func TestServerBeanDefaultDriver(t *testing.T) {
	err := gs.Configure(func(app gs.App) {
		app.Property("spring.go-zero-zrpc.addr", "127.0.0.1:0")
	}).Validate()
	assert.That(t, err).Nil()
}

// TestServerBeanAmbiguousDriver: once the application contributes its own
// Driver, an empty ${driver} is an ambiguity error naming the candidates.
func TestServerBeanAmbiguousDriver(t *testing.T) {
	err := gs.Configure(func(app gs.App) {
		app.Property("spring.go-zero-zrpc.addr", "127.0.0.1:0")
		app.Provide(func() Driver { return customDriver{} }).Name("api")
	}).Validate()
	assert.Error(t, err).Matches("go-zero-zrpc.driver")
}

// TestServerBeanNamedDriver: spring.go-zero-zrpc.driver names the bean the
// server is built through, and naming a bean that does not exist fails loud.
func TestServerBeanNamedDriver(t *testing.T) {
	err := gs.Configure(func(app gs.App) {
		app.Property("spring.go-zero-zrpc.addr", "127.0.0.1:0")
		app.Property("spring.go-zero-zrpc.driver", "api")
		app.Provide(func() Driver { return customDriver{} }).Name("api")
	}).Validate()
	assert.That(t, err).Nil()

	err = gs.Configure(func(app gs.App) {
		app.Property("spring.go-zero-zrpc.addr", "127.0.0.1:0")
		app.Property("spring.go-zero-zrpc.driver", "missing")
		app.Provide(func() Driver { return customDriver{} }).Name("api")
	}).Validate()
	assert.Error(t, err).Matches("missing")
}

type customDriver struct{}

func (customDriver) CreateServer(ctx context.Context, _ string, c Config) (*Server, error) {
	return DefaultDriver{}.CreateServer(ctx, "", c)
}

// TestServerAssembledFromDriverBean: the application's Driver bean — here one
// that supplies a native option AND a ServiceRegistrar — is what the server is
// built through; both run, the ServiceRegistrar once the server starts.
func TestServerAssembledFromDriverBean(t *testing.T) {
	addr := freeAddr(t)
	var registered, configured atomic.Bool
	var gotName atomic.Value
	gs.Configure(func(app gs.App) {
		app.Property("spring.go-zero-zrpc.addr", addr)
		app.Property("spring.go-zero-zrpc.name", "test")
		app.Property("spring.go-zero-zrpc.driver", "api")
		app.Provide(func() Driver {
			return driverFunc(func(_ context.Context, _ string, c Config) (*Server, error) {
				configured.Store(true)
				return NewServer(c, nil, func(name string, _ *grpc.Server) error {
					gotName.Store(name)
					registered.Store(true)
					return nil
				}, grpc.MaxRecvMsgSize(1<<20))
			})
		}).Name("api")
	}).RunTest(t, func(s *struct {
		Servers []gs.Server `autowire:"?"`
	}) {
		var got *Server
		for _, sv := range s.Servers {
			if v, ok := sv.(*Server); ok {
				got = v
			}
		}
		if got == nil {
			t.Fatal("go-zero zrpc server must exist when a Driver is provided")
		}
		waitServing(t, addr)
		assert.That(t, registered.Load()).True()
		assert.That(t, configured.Load()).True()
		assert.String(t, gotName.Load().(string)).Equal("test")
	})
}
