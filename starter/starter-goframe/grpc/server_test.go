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

package StarterGoFrameGRPC

import (
	"context"
	"fmt"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gogf/gf/contrib/rpc/grpcx/v2"
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/testing/assert"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
)

// TestNewInstance checks the returned instance: the registrar, the lifecycle's
// grpcx server and the configured address.
func TestNewInstance(t *testing.T) {
	cfg := newTestConfig("127.0.0.1:9000")
	cfg.Name = uniqueName()
	instance, err := NewInstance(cfg)
	assert.That(t, err).Nil()
	assert.That(t, instance.GRPC).NotNil()
	var _ *grpcx.GrpcServer = instance.svr
	assert.String(t, instance.Addr).Equal("127.0.0.1:9000")
}

// TestServerStarterRunStop checks that Run serves a service registered on the
// native registrar and returns nil once Stop has stopped it.
func TestServerStarterRunStop(t *testing.T) {
	addr := freeAddr(t)
	cfg := newTestConfig(addr)
	cfg.Name = uniqueName()
	instance, err := NewInstance(cfg)
	assert.That(t, err).Nil()
	healthpb.RegisterHealthServer(instance.GRPC, health.NewServer())
	server := NewServerStarter("test", instance)

	ctx := context.Background()
	done := make(chan error, 1)
	go func() { done <- server.Run(ctx, firedSignal{}) }()
	var stopOnce sync.Once
	stop := func() { stopOnce.Do(func() { _ = server.Stop(context.Background()) }) }
	defer stop()

	conn, err := grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	assert.That(t, err).Nil()
	defer conn.Close()

	waitListening(t, addr)

	// grpcx hands the bound listener to Serve asynchronously, so a call can
	// still land before Serve accepts; retry until it answers.
	var resp *healthpb.HealthCheckResponse
	for range 100 {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		resp, err = healthpb.NewHealthClient(conn).Check(ctx, &healthpb.HealthCheckRequest{})
		cancel()
		if err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	assert.That(t, err).Nil()
	assert.That(t, resp.GetStatus()).Equal(healthpb.HealthCheckResponse_SERVING)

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

// serverSeq numbers the native servers the tests build. goframe keeps its
// servers in one process-wide named registry, so every test server needs a
// name of its own.
var serverSeq atomic.Int64

// uniqueName returns a server name no earlier test has used.
func uniqueName() string {
	return fmt.Sprintf("goframe-grpc-test-%d", serverSeq.Add(1))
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

// waitListening blocks until addr accepts a TCP connection. grpcx binds its
// listener inside Start, which runs in a goroutine, so this is how a test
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
			t.Fatalf("goframe grpc server never listened on %s", addr)
		}
		time.Sleep(50 * time.Millisecond)
	}
}
