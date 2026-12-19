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
package StarterGoZeroREST

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/zeromicro/go-zero/rest"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/testing/assert"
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

// waitListening polls until addr accepts a TCP connection. go-zero binds the
// listener inside Start, so this is how a test knows the server is up.
func waitListening(t *testing.T, addr string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		conn, err := net.DialTimeout("tcp", addr, 100*time.Millisecond)
		if err == nil {
			_ = conn.Close()
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("go-zero rest server never listened on %s: %v", addr, err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// TestNewInstance checks the returned instance: the native server, the
// configured address and the effective name, and that a route mounted on the
// native server is in its route table.
func TestNewInstance(t *testing.T) {
	instance, err := NewInstance(Config{Addr: "127.0.0.1:8888", Name: "test"}, nil)
	assert.That(t, err).Nil()
	assert.That(t, instance.REST).NotNil()
	assert.String(t, instance.Name).Equal("test")
	assert.String(t, instance.Addr).Equal("127.0.0.1:8888")
	instance.REST.AddRoute(rest.Route{
		Method:  http.MethodGet,
		Path:    "/greet",
		Handler: func(http.ResponseWriter, *http.Request) {},
	})
	routes := instance.REST.Routes()
	assert.That(t, len(routes)).Equal(1)
	assert.String(t, routes[0].Path).Equal("/greet")

	// Without a name the service is called "go-zero".
	instance, err = NewInstance(Config{Addr: ":8888"}, nil)
	assert.That(t, err).Nil()
	assert.String(t, instance.Name).Equal("go-zero")
}

// TestNewInstanceBadAddr checks that an address that is not host:port fails at
// construction.
func TestNewInstanceBadAddr(t *testing.T) {
	_, err := NewInstance(Config{Addr: "no-port"}, nil)
	assert.Error(t, err).Matches("go-zero rest: parse addr")
}

// TestServerStarterRunStop drives the lifecycle on a real ephemeral port: a
// route mounted the way a Server bean mounts one, a real HTTP client hitting
// it, then Stop making Run return nil and the port being released.
func TestServerStarterRunStop(t *testing.T) {
	addr := freeAddr(t)
	instance, err := NewInstance(Config{Addr: addr, Name: "test"}, nil)
	assert.That(t, err).Nil()
	instance.REST.AddRoute(rest.Route{
		Method: http.MethodGet,
		Path:   "/greet",
		Handler: func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte("Hi, " + r.URL.Query().Get("name")))
		},
	})
	server := NewServerStarter("go-zero-rest", instance)

	ctx := context.Background()
	done := make(chan error, 1)
	go func() { done <- server.Run(ctx, firedSignal{}) }()

	waitListening(t, addr)
	resp, err := http.Get("http://" + addr + "/greet?name=world")
	assert.That(t, err).Nil()
	body, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	assert.That(t, err).Nil()
	assert.String(t, string(body)).Equal("Hi, world")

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
	_, err = http.Get("http://" + addr + "/greet?name=world")
	assert.That(t, err).NotNil()
}

// TestServerStarterOptions checks that the native run options reach the server:
// a custom 404 handler answers an unknown path.
func TestServerStarterOptions(t *testing.T) {
	addr := freeAddr(t)
	instance, err := NewInstance(Config{Addr: addr}, nil,
		rest.WithNotFoundHandler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte("custom not found"))
		})))
	assert.That(t, err).Nil()
	server := NewServerStarter("go-zero-rest", instance)

	ctx := context.Background()
	done := make(chan error, 1)
	go func() { done <- server.Run(ctx, firedSignal{}) }()
	defer func() { _ = server.Stop(context.Background()) }()

	waitListening(t, addr)
	resp, err := http.Get("http://" + addr + "/nope")
	assert.That(t, err).Nil()
	body, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	assert.That(t, err).Nil()
	assert.String(t, string(body)).Equal("custom not found")
	assert.Number(t, resp.StatusCode).Equal(http.StatusNotFound)
}

// TestServerBeanNamed checks that the server is built by the Server bean that
// carries the family's own name.
func TestServerBeanNamed(t *testing.T) {
	err := gs.Configure(func(app gs.App) {
		app.Property("spring.go-zero-rest.addr", "127.0.0.1:0")
		app.Provide(func() Server { return serverFunc(newEmptyInstance) }).Name("go-zero-rest")
	}).Validate()
	assert.That(t, err).Nil()
}

// TestServerBeanMissing checks that a process with no Server bean of the
// family's name fails validation; a bean named something else does not count.
func TestServerBeanMissing(t *testing.T) {
	err := gs.Configure(func(app gs.App) {
		app.Property("spring.go-zero-rest.addr", "127.0.0.1:0")
		app.Provide(func() Server { return serverFunc(newEmptyInstance) }).Name("other")
	}).Validate()
	assert.Error(t, err).Matches("go-zero-rest")
}

// TestNoConfigNoBeans checks that a process with no go-zero-rest configuration
// gets no server bean, so nothing is bound and nothing fails.
func TestNoConfigNoBeans(t *testing.T) {
	err := gs.Configure(func(app gs.App) {}).Validate()
	assert.That(t, err).Nil()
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
	got, err := newServer(&gs.ContextProvider{Context: context.Background()}, Config{Addr: ":8000"}, bean, nil)
	assert.That(t, err).Nil()
	starter, ok := got.(*ServerStarter)
	assert.That(t, ok).True()
	assert.String(t, starter.name).Equal("go-zero-rest")
	assert.That(t, starter.instance).NotNil()
	assert.String(t, gotName).Equal("go-zero-rest")
	assert.String(t, gotAddr).Equal(":8000")

	nilBean := serverFunc(func(_ context.Context, _ string, _ Config, _ *inbound.Runtime) (*Instance, error) {
		return nil, nil
	})
	_, err = newServer(&gs.ContextProvider{Context: context.Background()}, Config{Addr: ":8000"}, nilBean, nil)
	assert.Error(t, err).Matches("nil instance")

	failingBean := serverFunc(func(_ context.Context, _ string, _ Config, _ *inbound.Runtime) (*Instance, error) {
		return nil, errors.New("boom")
	})
	_, err = newServer(&gs.ContextProvider{Context: context.Background()}, Config{Addr: ":8000"}, failingBean, nil)
	assert.Error(t, err).Matches("boom")
}

// serverFunc adapts a function to the Server interface for tests.
type serverFunc func(ctx context.Context, name string, config Config, runtime *inbound.Runtime) (*Instance, error)

func (f serverFunc) Build(ctx context.Context, name string, config Config, runtime *inbound.Runtime) (*Instance, error) {
	return f(ctx, name, config, runtime)
}

// newEmptyInstance is a serverFunc body that builds the standard assembly.
func newEmptyInstance(_ context.Context, _ string, config Config, _ *inbound.Runtime) (*Instance, error) {
	return NewInstance(config, nil)
}

// TestServerAssembledFromServerBean checks that the application's Server bean
// is what the server is built through: here one that supplies a native run
// option, with the server carrying the effective name.
func TestServerAssembledFromServerBean(t *testing.T) {
	addr := freeAddr(t)
	var built, configured atomic.Bool
	gs.Configure(func(app gs.App) {
		app.Property("spring.go-zero-rest.addr", addr)
		app.Property("spring.go-zero-rest.name", "test")
		app.Provide(func() Server {
			return serverFunc(func(_ context.Context, _ string, c Config, _ *inbound.Runtime) (*Instance, error) {
				configured.Store(true)
				instance, err := NewInstance(c, nil, rest.WithNotFoundHandler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					http.Error(w, "not found", http.StatusNotFound)
				})))
				if err != nil {
					return nil, err
				}
				if instance.Name != "test" {
					return nil, fmt.Errorf("name %q", instance.Name)
				}
				built.Store(true)
				return instance, nil
			})
		}).Name("go-zero-rest")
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
			t.Fatal("go-zero rest server must exist when a Server bean is provided")
		}
		waitListening(t, addr)
		assert.That(t, built.Load()).True()
		assert.That(t, configured.Load()).True()
	})
}
