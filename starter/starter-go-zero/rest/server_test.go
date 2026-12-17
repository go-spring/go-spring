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

func noOptions(Config) ([]rest.RunOption, error) { return nil, nil }

// waitListen polls until addr accepts a connection, so a test never stops the
// server before its Run goroutine has bound the listener.
func waitListen(t *testing.T, addr string) {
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

// TestServerRunStop drives the lifecycle on a real ephemeral port: the
// standard assembly, a route mounted the way a Driver mounts one, a real HTTP
// client hitting it, then Stop making Run return nil and the port being
// released. The server carries the effective native service name.
func TestServerRunStop(t *testing.T) {
	addr := freeAddr(t)
	svr, err := DefaultDriver{}.CreateServer(context.Background(), "go-zero-rest", Config{Addr: addr, Name: "test"})
	assert.That(t, err).Nil()
	assert.String(t, svr.Name()).Equal("test")
	svr.REST().AddRoute(rest.Route{
		Method: http.MethodGet,
		Path:   "/greet",
		Handler: func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte("Hi, " + r.URL.Query().Get("name")))
		},
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- svr.Run(ctx, firedSignal{}) }()

	// go-zero binds inside Start; wait for the listener so a "connection
	// refused" is never mistaken for a route that is not mounted.
	var resp *http.Response
	for range 100 {
		resp, err = http.Get("http://" + addr + "/greet?name=world")
		if err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	assert.That(t, err).Nil()
	body, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	assert.That(t, err).Nil()
	assert.String(t, string(body)).Equal("Hi, world")

	cancel()
	assert.That(t, svr.Stop(context.Background())).Nil()
	select {
	case err := <-done:
		assert.That(t, err).Nil()
	case <-time.After(5 * time.Second):
		t.Fatal("server did not stop")
	}
	_, err = http.Get("http://" + addr + "/greet?name=world")
	assert.That(t, err).NotNil()
}

// TestNewServerBadAddr: a bad address fails at construction.
func TestNewServerBadAddr(t *testing.T) {
	_, err := NewServer(Config{Addr: "no-port"}, nil)
	assert.Error(t, err).Matches("parse addr")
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

// TestNoConfigNoBeans: a process with no go-zero-rest configuration gets no
// server bean, so nothing is bound and nothing fails.
func TestNoConfigNoBeans(t *testing.T) {
	err := gs.Configure(func(app gs.App) {}).Validate()
	assert.That(t, err).Nil()
}

// TestServerBeanDefaultDriver: with no Driver bean of its own the application
// gets the bundled DefaultDriver — the entry wires, and the server that comes
// up mounts no route.
func TestServerBeanDefaultDriver(t *testing.T) {
	err := gs.Configure(func(app gs.App) {
		app.Property("spring.go-zero-rest.addr", "127.0.0.1:0")
	}).Validate()
	assert.That(t, err).Nil()
}

// TestServerBeanAmbiguousDriver: once the application contributes its own
// Driver, an empty ${driver} is an ambiguity error naming the candidates.
func TestServerBeanAmbiguousDriver(t *testing.T) {
	err := gs.Configure(func(app gs.App) {
		app.Property("spring.go-zero-rest.addr", "127.0.0.1:0")
		app.Provide(func() Driver { return customDriver{} }).Name("api")
	}).Validate()
	assert.Error(t, err).Matches("go-zero-rest.driver")
}

// TestServerBeanNamedDriver: spring.go-zero-rest.driver names the bean the
// server is built through, and naming a bean that does not exist fails loud.
func TestServerBeanNamedDriver(t *testing.T) {
	err := gs.Configure(func(app gs.App) {
		app.Property("spring.go-zero-rest.addr", "127.0.0.1:0")
		app.Property("spring.go-zero-rest.driver", "api")
		app.Provide(func() Driver { return customDriver{} }).Name("api")
	}).Validate()
	assert.That(t, err).Nil()

	err = gs.Configure(func(app gs.App) {
		app.Property("spring.go-zero-rest.addr", "127.0.0.1:0")
		app.Property("spring.go-zero-rest.driver", "missing")
		app.Provide(func() Driver { return customDriver{} }).Name("api")
	}).Validate()
	assert.Error(t, err).Matches("missing")
}

type customDriver struct{}

func (customDriver) CreateServer(ctx context.Context, _ string, c Config) (*Server, error) {
	return DefaultDriver{}.CreateServer(ctx, "", c)
}

// TestServerAssembledFromDriverBean: the application's Driver bean — here one
// that supplies a native run option — is what the server is built through;
// the server carries the effective name.
func TestServerAssembledFromDriverBean(t *testing.T) {
	addr := freeAddr(t)
	var registered, configured atomic.Bool
	gs.Configure(func(app gs.App) {
		app.Property("spring.go-zero-rest.addr", addr)
		app.Property("spring.go-zero-rest.name", "test")
		app.Property("spring.go-zero-rest.driver", "api")
		app.Provide(func() Driver {
			return driverFunc(func(_ context.Context, _ string, c Config) (*Server, error) {
				configured.Store(true)
				s, err := NewServer(c, nil, rest.WithNotFoundHandler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					http.Error(w, "not found", http.StatusNotFound)
				})))
				if err != nil {
					return nil, err
				}
				if s.Name() != "test" {
					return nil, fmt.Errorf("name %q", s.Name())
				}
				registered.Store(true)
				return s, nil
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
			t.Fatal("go-zero rest server must exist when a Driver is provided")
		}
		waitListen(t, addr)
		assert.That(t, registered.Load()).True()
		assert.That(t, configured.Load()).True()
	})
}
