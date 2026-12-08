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
	"net"
	"testing"
	"time"

	"github.com/cloudwego/kitex/client"
	"github.com/cloudwego/kitex/client/genericclient"
	"github.com/cloudwego/kitex/pkg/generic"
	"github.com/cloudwego/kitex/server"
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
	_ = ln.Close()
	return addr
}

// TestNewServerBadAddr: an unresolvable Addr fails at construction.
func TestNewServerBadAddr(t *testing.T) {
	_, err := NewServer(Config{Addr: "bad addr"}, func(server.Server) error { return nil })
	assert.Error(t, err).Matches("kitex: resolve addr")
}

// TestNewServerRegisterError: a failing ServiceRegister fails at construction.
func TestNewServerRegisterError(t *testing.T) {
	_, err := NewServer(Config{Addr: freeAddr(t)}, func(server.Server) error {
		return assertErr{}
	})
	assert.Error(t, err).Matches("kitex: register service")
}

type assertErr struct{}

func (assertErr) Error() string { return "register failed" }

// echoService is a generic (IDL-driven) handler: the request arrives as a
// JSON string and the response is returned the same way.
type echoService struct{}

func (echoService) GenericCall(ctx context.Context, method string, request any) (any, error) {
	return request, nil
}

// TestServerRunStop drives the lifecycle on a real ephemeral port with a real
// kitex client. Both sides are generic over testdata/echo.thrift, so the test
// needs no generated code: the ServiceRegister mounts the generic service, the
// client round-trips an Echo call, and Stop makes Run return nil.
func TestServerRunStop(t *testing.T) {
	p, err := generic.NewThriftFileProvider("echo.thrift", "testdata")
	assert.That(t, err).Nil()
	g, err := generic.JSONThriftGeneric(p)
	assert.That(t, err).Nil()

	addr := freeAddr(t)
	svr, err := NewServer(Config{Addr: addr, Name: "echo"}, func(s server.Server) error {
		return s.RegisterService(generic.ServiceInfoWithGeneric(g), &echoService{})
	}, server.WithGeneric(g))
	assert.That(t, err).Nil()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- svr.Run(ctx, firedSignal{}) }()

	// Kitex binds inside Run; a client retries transparently, so the first
	// call simply waits for the listener to come up.
	cli, err := genericclient.NewClient("echo", g, client.WithHostPorts(addr))
	assert.That(t, err).Nil()
	callCtx, cancelCall := context.WithTimeout(ctx, 5*time.Second)
	defer cancelCall()
	resp, err := cli.GenericCall(callCtx, "Echo", `{"message":"hello"}`)
	assert.That(t, err).Nil()
	assert.String(t, resp.(string)).Equal(`{"message":"hello"}`)

	cancel()
	assert.That(t, svr.Stop(context.Background())).Nil()
	select {
	case err := <-done:
		assert.That(t, err).Nil()
	case <-time.After(5 * time.Second):
		t.Fatal("server did not stop")
	}
}
