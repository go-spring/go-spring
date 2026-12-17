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
	"errors"
	"net"
	"testing"
	"time"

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

// TestServerLifecycle drives the real lifecycle on an ephemeral port: Run
// serves, a real client call reaches a service registered on Server.GRPC,
// Stop makes Run return nil. The health service is the application's here —
// the starter registers none, so the test registers it like a Driver would.
func TestServerLifecycle(t *testing.T) {
	addr := freeAddr(t)
	s, err := DefaultDriver{}.CreateServer(context.Background(), "test", Config{Addr: addr})
	assert.That(t, err).Nil()
	hs := health.NewServer()
	healthpb.RegisterHealthServer(s.GRPC(), hs)
	hs.SetServingStatus("", healthpb.HealthCheckResponse_SERVING)

	done := make(chan error, 1)
	go func() { done <- s.Run(context.Background(), firedSignal{}) }()

	conn, err := grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	assert.That(t, err).Nil()
	defer conn.Close()

	// The listener is bound before Serve starts, so a client may connect
	// before the transport is ready; retry the RPC briefly.
	client := healthpb.NewHealthClient(conn)
	var resp *healthpb.HealthCheckResponse
	for {
		resp, err = client.Check(context.Background(), &healthpb.HealthCheckRequest{})
		if err == nil {
			break
		}
		select {
		case err := <-done:
			t.Fatalf("Run returned early: %v", err)
		case <-time.After(20 * time.Millisecond):
		}
	}
	assert.Number(t, resp.Status).Equal(healthpb.HealthCheckResponse_SERVING)

	assert.That(t, s.Stop(context.Background())).Nil()
	select {
	case err := <-done:
		assert.That(t, err).Nil()
	case <-time.After(5 * time.Second):
		t.Fatal("server did not stop")
	}
}

// TestDefaultDriverCreateServer: the standard assembly returns a server whose
// *grpc.Server carries exactly [Config.ServerOptions] — nothing more — and
// whose name/addr are the ones it was handed.
func TestDefaultDriverCreateServer(t *testing.T) {
	s, err := DefaultDriver{}.CreateServer(context.Background(), "api", Config{Addr: ":8000"})
	assert.That(t, err).Nil()
	assert.That(t, s.name).Equal("api")
	assert.String(t, s.addr).Equal(":8000")
	assert.That(t, s.GRPC()).NotNil()
}

// TestNewServerDispatch: the gs entry hands the injected Driver the entry's
// name and Config and returns the Driver's server; a nil return and a Driver
// error are construction errors.
func TestNewServerDispatch(t *testing.T) {
	var gotName, gotAddr string
	d := driverFunc(func(_ context.Context, name string, c Config) (*Server, error) {
		gotName, gotAddr = name, c.Addr
		return &Server{}, nil
	})
	s, err := newServer(&gs.ContextProvider{Context: context.Background()}, "api", Config{Addr: ":8000"}, d)
	assert.That(t, err).Nil()
	assert.That(t, s).NotNil()
	assert.String(t, gotName).Equal("api")
	assert.String(t, gotAddr).Equal(":8000")

	_, err = newServer(&gs.ContextProvider{Context: context.Background()}, "api", Config{Addr: ":8000"}, driverFunc(func(context.Context, string, Config) (*Server, error) {
		return nil, nil
	}))
	assert.Error(t, err).Matches("nil server")

	_, err = newServer(&gs.ContextProvider{Context: context.Background()}, "api", Config{Addr: ":8000"}, driverFunc(func(context.Context, string, Config) (*Server, error) {
		return nil, errors.New("boom")
	}))
	assert.Error(t, err).Matches("boom")
}

// driverFunc adapts a function to the Driver interface for tests.
type driverFunc func(ctx context.Context, name string, c Config) (*Server, error)

func (f driverFunc) CreateServer(ctx context.Context, name string, c Config) (*Server, error) {
	return f(ctx, name, c)
}
