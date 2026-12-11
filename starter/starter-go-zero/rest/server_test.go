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
	"io"
	"net"
	"net/http"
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

// TestServerRunStop drives the lifecycle on a real ephemeral port: a real
// HTTP client hits the route mounted by the Driver, then Stop makes
// Run return nil and the port is released.
func TestServerRunStop(t *testing.T) {
	addr := freeAddr(t)
	svr, err := DefaultDriver{}.CreateServer(context.Background(), "test", Config{Addr: addr, Name: "test"})
	assert.That(t, err).Nil()
	func(s *rest.Server) {
		s.AddRoute(rest.Route{
			Method: http.MethodGet,
			Path:   "/greet",
			Handler: func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte("Hi, " + r.URL.Query().Get("name")))
			},
		})
	}(svr.REST())
	assert.That(t, err).Nil()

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
