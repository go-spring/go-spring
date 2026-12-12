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

	"github.com/zeromicro/go-zero/zrpc"
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/testing/assert"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/health"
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

func noOptions(Config, *zrpc.RpcServerConf) ([]grpc.ServerOption, error) { return nil, nil }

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
// RegisterFunc mounts grpc_health_v1, a real grpc client checks it, then Stop
// makes Run return nil.
func TestServerRunStop(t *testing.T) {
	addr := freeAddr(t)
	svr, err := NewServer(Config{Addr: addr, Name: "test"}, noOptions, func(s *grpc.Server) error {
		healthpb.RegisterHealthServer(s, health.NewServer())
		return nil
	})
	assert.That(t, err).Nil()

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

	cancel()
	assert.That(t, svr.Stop(context.Background())).Nil()
	select {
	case err := <-done:
		assert.That(t, err).Nil()
	case <-time.After(5 * time.Second):
		t.Fatal("server did not stop")
	}
}

// TestOptionsFuncError: an error from the OptionsFunc fails the construction.
func TestOptionsFuncError(t *testing.T) {
	_, err := NewServer(Config{Addr: freeAddr(t)}, func(Config, *zrpc.RpcServerConf) ([]grpc.ServerOption, error) {
		return nil, errors.New("boom")
	}, func(*grpc.Server) error { return nil })
	assert.Error(t, err).Matches("go-zero zrpc: apply options")
}

// TestRegisterFuncError: zrpc runs its register callback inside Start, when the
// *grpc.Server exists, so a RegisterFunc error cannot fail NewServer; Run
// reports it as a start failure instead.
func TestRegisterFuncError(t *testing.T) {
	svr, err := NewServer(Config{Addr: freeAddr(t)}, noOptions, func(*grpc.Server) error {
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
	// Start continues to Serve even when the RegisterFunc failed; wait for the
	// listener so Stop, and its process-wide shutdown, cannot race the server's
	// own shutdown-listener registration.
	waitTCP(t, svr.cfg.Addr)
}

// TestNoRegisterFuncNoServer: without the application's RegisterFunc the
// starter creates no server bean at all.
func TestNoRegisterFuncNoServer(t *testing.T) {
	gs.Web(false).Configure(func(app gs.App) {
		app.Property("spring.go-zero-zrpc.addr", "127.0.0.1:0")
	}).RunTest(t, func(s *struct {
		Servers []gs.Server `autowire:"?"`
	}) {
		for _, sv := range s.Servers {
			if _, ok := sv.(*Server); ok {
				t.Fatal("go-zero zrpc server must not exist without a RegisterFunc")
			}
		}
	})
}

// TestServerAssembledFromBeans: with a RegisterFunc the server bean exists, the
// RegisterFunc receives the native gRPC server and the application's
// OptionsFunc replaces the starter's no-op default.
func TestServerAssembledFromBeans(t *testing.T) {
	addr := freeAddr(t)
	var registered, configured atomic.Bool
	gs.Web(false).Configure(func(app gs.App) {
		app.Property("spring.go-zero-zrpc.addr", addr)
		app.Property("spring.go-zero-zrpc.name", "test")
		app.Provide(func() OptionsFunc {
			return func(c Config, conf *zrpc.RpcServerConf) ([]grpc.ServerOption, error) {
				configured.Store(true)
				return []grpc.ServerOption{grpc.MaxRecvMsgSize(1 << 20)}, nil
			}
		})
		app.Provide(func() RegisterFunc {
			return func(s *grpc.Server) error {
				registered.Store(true)
				healthpb.RegisterHealthServer(s, health.NewServer())
				return nil
			}
		})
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
			t.Fatal("go-zero zrpc server must exist when a RegisterFunc is provided")
		}
		waitServing(t, addr)
		assert.That(t, registered.Load()).True()
		assert.That(t, configured.Load()).True()
	})
}

// TestDefaultOptionsFunc: with only a RegisterFunc, the starter's no-op
// OptionsFunc bean lets the server assemble.
func TestDefaultOptionsFunc(t *testing.T) {
	addr := freeAddr(t)
	var registered atomic.Bool
	gs.Web(false).Configure(func(app gs.App) {
		app.Property("spring.go-zero-zrpc.addr", addr)
		app.Provide(func() RegisterFunc {
			return func(s *grpc.Server) error {
				registered.Store(true)
				healthpb.RegisterHealthServer(s, health.NewServer())
				return nil
			}
		})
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
			t.Fatal("go-zero zrpc server must exist with the default OptionsFunc")
		}
		waitServing(t, addr)
		assert.That(t, registered.Load()).True()
	})
}
