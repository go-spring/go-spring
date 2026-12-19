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
package StarterKratosGRPC

import (
	"context"
	"net"
	"sync"
	"testing"
	"time"

	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/testing/assert"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/protobuf/types/known/emptypb"
)

// TestNewInstance checks the returned instance: the configured address, a
// native transport server that accepts a registered service, and the
// kratos.App that carries the configured service name.
func TestNewInstance(t *testing.T) {
	cfg := newTestConfig("127.0.0.1:0")
	cfg.Name = "demo"
	instance, err := NewInstance(cfg)
	assert.That(t, err).Nil()
	assert.String(t, instance.Addr).Equal("127.0.0.1:0")
	assert.That(t, instance.GRPC).NotNil()
	assert.That(t, instance.App).NotNil()
	assert.String(t, instance.App.Name()).Equal("demo")
	instance.GRPC.RegisterService(&echoService, echoSvc{})
	_, ok := instance.GRPC.GetServiceInfo()["test.Echo"]
	assert.That(t, ok).True()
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

// freeAddr asks the kernel for a port that is free right now.
func freeAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	assert.That(t, err).Nil()
	addr := ln.Addr().String()
	assert.That(t, ln.Close()).Nil()
	return addr
}

// echoService is a hand-written ServiceDesc so the test needs no generated
// code. kratos' grpc server already registers grpc.health.v1.Health itself,
// so the stock health service cannot stand in for "a service the application
// registered".
type echoSvc struct{}

func (echoSvc) Echo(context.Context, *emptypb.Empty) (*emptypb.Empty, error) {
	return &emptypb.Empty{}, nil
}

var echoService = grpc.ServiceDesc{
	ServiceName: "test.Echo",
	HandlerType: (*interface {
		Echo(context.Context, *emptypb.Empty) (*emptypb.Empty, error)
	})(nil),
	Methods: []grpc.MethodDesc{{
		MethodName: "Echo",
		Handler: func(srv interface{}, ctx context.Context, dec func(interface{}) error, interceptor grpc.UnaryServerInterceptor) (interface{}, error) {
			in := new(emptypb.Empty)
			if err := dec(in); err != nil {
				return nil, err
			}
			if interceptor == nil {
				return in, nil
			}
			info := &grpc.UnaryServerInfo{Server: srv, FullMethod: "/test.Echo/Echo"}
			handler := func(ctx context.Context, req interface{}) (interface{}, error) {
				return req.(*emptypb.Empty), nil
			}
			return interceptor(ctx, in, info, handler)
		},
	}},
}

// TestServerStarterRunStop checks that Run serves a registered service to a
// real client and that Stop returns Run to nil.
func TestServerStarterRunStop(t *testing.T) {
	addr := freeAddr(t)
	instance, err := NewInstance(newTestConfig(addr))
	assert.That(t, err).Nil()
	instance.GRPC.RegisterService(&echoService, echoSvc{})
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

	// kratos binds the listener inside app.Run; retry until it answers.
	for range 100 {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		err = conn.Invoke(ctx, "/test.Echo/Echo", &emptypb.Empty{}, &emptypb.Empty{})
		cancel()
		if err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	assert.That(t, err).Nil()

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
