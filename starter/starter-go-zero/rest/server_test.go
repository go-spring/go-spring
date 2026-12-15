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

// TestServerRunStop drives the lifecycle on a real ephemeral port: a real HTTP
// client hits the route mounted by the RegisterFunc, then Stop makes Run
// return nil and the port is released. The RegisterFunc is handed the effective
// native service name.
func TestServerRunStop(t *testing.T) {
	addr := freeAddr(t)
	var gotName atomic.Value
	svr, err := NewServer(Config{Addr: addr, Name: "test"}, nil, noOptions, func(name string, s *rest.Server) error {
		gotName.Store(name)
		s.AddRoute(rest.Route{
			Method: http.MethodGet,
			Path:   "/greet",
			Handler: func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte("Hi, " + r.URL.Query().Get("name")))
			},
		})
		return nil
	})
	assert.That(t, err).Nil()
	assert.String(t, gotName.Load().(string)).Equal("test")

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

// TestOptionsFuncError: an error from the OptionsFunc fails the construction.
func TestOptionsFuncError(t *testing.T) {
	_, err := NewServer(Config{Addr: freeAddr(t)}, nil, func(Config) ([]rest.RunOption, error) {
		return nil, errors.New("boom")
	}, func(string, *rest.Server) error { return nil })
	assert.Error(t, err).Matches("go-zero rest: build server options")
}

// TestRegisterFuncError: an error from the RegisterFunc fails the construction.
func TestRegisterFuncError(t *testing.T) {
	_, err := NewServer(Config{Addr: freeAddr(t)}, nil, noOptions, func(string, *rest.Server) error {
		return errors.New("boom")
	})
	assert.Error(t, err).Matches("failed to register routes on the go-zero rest server")
}

// TestNoRegisterFuncFails: a configured server without a RegisterFunc fails at
// dependency resolution instead of silently serving nothing.
func TestNoRegisterFuncFails(t *testing.T) {
	err := gs.Configure(func(app gs.App) {
		app.Property("spring.go-zero-rest.addr", "127.0.0.1:0")
	}).Validate()
	assert.Error(t, err).Matches("RegisterFunc")
}

// TestServerAssembledFromBeans: with a RegisterFunc the server bean exists, the
// RegisterFunc is handed the effective name and the application's OptionsFunc
// replaces the starter's no-op default.
func TestServerAssembledFromBeans(t *testing.T) {
	addr := freeAddr(t)
	var registered, configured atomic.Bool
	var gotName atomic.Value
	gs.Web(false).Configure(func(app gs.App) {
		app.Property("spring.go-zero-rest.addr", addr)
		app.Property("spring.go-zero-rest.name", "test")
		app.Provide(func() OptionsFunc {
			return func(Config) ([]rest.RunOption, error) {
				configured.Store(true)
				return []rest.RunOption{
					rest.WithNotFoundHandler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
						http.Error(w, "not found", http.StatusNotFound)
					})),
				}, nil
			}
		})
		app.Provide(func() RegisterFunc {
			return func(name string, _ *rest.Server) error {
				gotName.Store(name)
				registered.Store(true)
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
			t.Fatal("go-zero rest server must exist when a RegisterFunc is provided")
		}
		waitListen(t, addr)
		assert.That(t, registered.Load()).True()
		assert.That(t, configured.Load()).True()
		assert.String(t, gotName.Load().(string)).Equal("test")
	})
}

// TestDefaultOptionsFunc: with only a RegisterFunc, the starter's no-op
// OptionsFunc bean lets the server assemble.
func TestDefaultOptionsFunc(t *testing.T) {
	addr := freeAddr(t)
	var registered atomic.Bool
	gs.Web(false).Configure(func(app gs.App) {
		app.Property("spring.go-zero-rest.addr", addr)
		app.Provide(func() RegisterFunc {
			return func(string, *rest.Server) error {
				registered.Store(true)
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
			t.Fatal("go-zero rest server must exist with the default OptionsFunc")
		}
		waitListen(t, addr)
		assert.That(t, registered.Load()).True()
	})
}
