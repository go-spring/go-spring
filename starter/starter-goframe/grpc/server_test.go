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
	"net"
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

// TestServerEcho starts a real grpcx server on an ephemeral port, registers
// the standard health service through the hook and checks a real client call
// lands on it.
func TestServerEcho(t *testing.T) {
	addr := freeAddr(t)
	svr, err := newServer("test", Config{Addr: addr}, noopOptions, func(_ string, s *Server) error {
		healthpb.RegisterHealthServer(s.GRPC(), health.NewServer())
		return nil
	})
	assert.That(t, err).Nil()
	var _ *grpcx.GrpcServer = svr.svr

	done := make(chan error, 1)
	go func() { done <- svr.Run(context.Background(), firedSignal{}) }()
	defer func() {
		_ = svr.Stop(context.Background())
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("server did not stop")
		}
	}()

	conn, err := grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	assert.That(t, err).Nil()
	defer conn.Close()

	// The listener is bound asynchronously by Start; retry until it answers.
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
}

// noopOptions adds no server options.
func noopOptions(Config) ([]grpc.ServerOption, error) { return nil, nil }
