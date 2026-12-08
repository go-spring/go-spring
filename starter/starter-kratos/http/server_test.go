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
package StarterKratosHTTP

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"testing"
	"time"

	khttp "github.com/go-kratos/kratos/v2/transport/http"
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

// TestServerHello starts a real kratos HTTP transport server on an ephemeral
// port with a plain handler bound through the hook and checks a real HTTP
// call reaches it.
func TestServerHello(t *testing.T) {
	addr := freeAddr(t)
	svr, err := NewServer(Config{Addr: addr}, func(s *khttp.Server) error {
		s.HandlePrefix("/hello", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte("Hello World!"))
		}))
		return nil
	})
	assert.That(t, err).Nil()
	assert.That(t, svr.app).NotNil()

	done := make(chan error, 1)
	go func() { done <- svr.Run(context.Background(), firedSignal{}) }()
	defer func() {
		_ = svr.Stop(context.Background())
		select {
		case err := <-done:
			assert.That(t, err).Nil()
		case <-time.After(5 * time.Second):
			t.Fatal("server did not stop")
		}
	}()

	// kratos binds the listener inside app.Run; retry until it answers.
	var resp *http.Response
	var body []byte
	for range 100 {
		resp, err = http.Get("http://" + addr + "/hello")
		if err == nil {
			body, _ = io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	assert.That(t, err).Nil()
	assert.That(t, resp.StatusCode).Equal(http.StatusOK)
	assert.String(t, string(body)).Equal("Hello World!")
}

// TestNewServerRegisterError: a failing hook fails at construction.
func TestNewServerRegisterError(t *testing.T) {
	_, err := NewServer(Config{Addr: "127.0.0.1:0"}, func(s *khttp.Server) error {
		return errors.New("boom")
	})
	assert.Error(t, err).Matches("register kratos http service")
}
