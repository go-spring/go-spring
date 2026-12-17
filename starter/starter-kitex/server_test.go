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
	"errors"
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
	_, err := NewServer(Config{Addr: "bad addr"})
	assert.Error(t, err).Matches("kitex: resolve addr")
}

// TestDefaultDriverCreateServer: the standard assembly returns the server with
// the configured options only — the generic option a driver would add is not
// there — and a driver hands extra options to NewServer itself.
func TestDefaultDriverCreateServer(t *testing.T) {
	s, err := DefaultDriver{}.CreateServer(context.Background(), "kitex", Config{Addr: "127.0.0.1:0"})
	assert.That(t, err).Nil()
	assert.That(t, s.Server() != nil).True()

	p, err := generic.NewThriftFileProvider("echo.thrift", "testdata")
	assert.That(t, err).Nil()
	g, err := generic.JSONThriftGeneric(p)
	assert.That(t, err).Nil()
	s2, err := NewServer(Config{Addr: "127.0.0.1:0"}, server.WithGeneric(g))
	assert.That(t, err).Nil()
	assert.That(t, s2.Server().RegisterService(generic.ServiceInfoWithGeneric(g), &echoService{})).Nil()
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

// TestNoKitexConfigNoBeans: a process with no kitex configuration gets no
// server bean, so nothing is bound and nothing fails.
func TestNoKitexConfigNoBeans(t *testing.T) {
	err := gs.Configure(func(gs.App) {}).Validate()
	assert.That(t, err).Nil()
}

// TestServerBeanBound: a configured family produces the server bean, which
// means the required addr is bound and its absence fails validation.
func TestServerBeanBound(t *testing.T) {
	err := gs.Configure(func(app gs.App) {
		// The module activates on the family prefix; name alone is enough to
		// activate it and leave addr missing.
		app.Property("spring.kitex.name", "echo")
	}).Validate()
	assert.Error(t, err).Matches("addr")
}

// TestServerBeanAmbiguousDriver: once the application contributes its own
// Driver, an empty ${driver} is an ambiguity error naming the candidates —
// the starter never picks one.
func TestServerBeanAmbiguousDriver(t *testing.T) {
	err := gs.Configure(func(app gs.App) {
		app.Property("spring.kitex.addr", "127.0.0.1:0")
		app.Provide(func() Driver { return customDriver{} }).Name("api")
	}).Validate()
	assert.Error(t, err).Matches("kitex.driver")
}

// TestServerBeanNamedDriver: spring.kitex.driver names the bean the server is
// built through, and naming a bean that does not exist fails loud.
func TestServerBeanNamedDriver(t *testing.T) {
	err := gs.Configure(func(app gs.App) {
		app.Property("spring.kitex.addr", "127.0.0.1:0")
		app.Property("spring.kitex.driver", "api")
		app.Provide(func() Driver { return customDriver{} }).Name("api")
	}).Validate()
	assert.That(t, err).Nil()

	err = gs.Configure(func(app gs.App) {
		app.Property("spring.kitex.addr", "127.0.0.1:0")
		app.Property("spring.kitex.driver", "missing")
		app.Provide(func() Driver { return customDriver{} }).Name("api")
	}).Validate()
	assert.Error(t, err).Matches("missing")
}

type customDriver struct{}

func (customDriver) CreateServer(ctx context.Context, _ string, c Config) (*Server, error) {
	return DefaultDriver{}.CreateServer(ctx, "", c)
}

// echoService is a generic (IDL-driven) handler: the request arrives as a
// JSON string and the response is returned the same way.
type echoService struct{}

func (echoService) GenericCall(ctx context.Context, method string, request any) (any, error) {
	return request, nil
}

// TestServerRunStop drives the lifecycle on a real ephemeral port with a real
// kitex client. Both sides are generic over testdata/echo.thrift, so the test
// needs no generated code. A driver mounts the generic service through a
// native option and registers the handler, which is the whole extension
// surface, before the client round-trips an Echo call and Stop makes Run
// return nil.
func TestServerRunStop(t *testing.T) {
	p, err := generic.NewThriftFileProvider("echo.thrift", "testdata")
	assert.That(t, err).Nil()
	g, err := generic.JSONThriftGeneric(p)
	assert.That(t, err).Nil()

	addr := freeAddr(t)
	svr, err := NewServer(Config{Addr: addr, Name: "echo"}, server.WithGeneric(g))
	assert.That(t, err).Nil()
	assert.That(t, svr.Server().RegisterService(generic.ServiceInfoWithGeneric(g), &echoService{})).Nil()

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
