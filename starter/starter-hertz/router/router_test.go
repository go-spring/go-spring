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

package router

import (
	"bytes"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/cloudwego/hertz/pkg/app/server"
	"go-spring.org/stdlib/httpsvr"
	"go-spring.org/stdlib/testing/assert"
)

// serve mounts the routers on a real listener and returns its base URL. The
// adaptor writes straight to the connection, so the in-process ut helper,
// which has no connection, cannot drive it.
func serve(t *testing.T, routers ...httpsvr.Router) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	assert.That(t, err).Nil()
	addr := ln.Addr().String()
	assert.That(t, ln.Close()).Nil()

	h := server.New(server.WithHostPorts(addr))
	assert.That(t, Mount(h, routers)).Nil()
	go func() { _ = h.Run() }()
	t.Cleanup(func() { _ = h.Close() })
	for start := time.Now(); ; {
		c, err := net.DialTimeout("tcp", addr, 50*time.Millisecond)
		if err == nil {
			_ = c.Close()
			break
		}
		if time.Since(start) > 5*time.Second {
			t.Fatalf("server on %s never came up", addr)
		}
		time.Sleep(10 * time.Millisecond)
	}
	return "http://" + addr
}

func TestMountRequestAndPathValue(t *testing.T) {
	base := serve(t, httpsvr.Router{Method: http.MethodGet, Pattern: "/greet/{name}", Handler: func(w http.ResponseWriter, r *http.Request) {
		rc := NewRequestContext(r, w)
		w.Header().Set("X-Name", rc.PathValue("name"))
		fmt.Fprint(w, "Hello, "+rc.PathValue("name"))
	}})
	resp, err := http.Get(base + "/greet/Ada?verbose=true") //nolint:gosec // the test dials its own server
	assert.That(t, err).Nil()
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	assert.That(t, resp.StatusCode).Equal(http.StatusOK)
	assert.That(t, resp.Header.Get("X-Name")).Equal("Ada")
	assert.That(t, string(body)).Equal("Hello, Ada")
}

func TestMountRequestBodyAndHeaders(t *testing.T) {
	var gotMethod, gotCT, gotBody string
	base := serve(t, httpsvr.Router{Method: http.MethodPost, Pattern: "/orders", Handler: func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotCT = r.Method, r.Header.Get("Content-Type")
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		w.WriteHeader(http.StatusCreated)
	}})
	req, _ := http.NewRequest(http.MethodPost, base+"/orders", bytes.NewBufferString(`{"item":"book"}`))
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	assert.That(t, err).Nil()
	_ = resp.Body.Close()
	assert.That(t, resp.StatusCode).Equal(http.StatusCreated)
	assert.That(t, gotMethod).Equal(http.MethodPost)
	assert.That(t, gotCT).Equal("application/json")
	assert.That(t, gotBody).Equal(`{"item":"book"}`)
}

func TestMountStream(t *testing.T) {
	base := serve(t, httpsvr.Router{Method: http.MethodGet, Pattern: "/ticks", Handler: func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: 1\n")
		w.(http.Flusher).Flush()
		time.Sleep(200 * time.Millisecond)
		fmt.Fprint(w, "data: 2\n")
	}})
	resp, err := http.Get(base + "/ticks") //nolint:gosec // the test dials its own server
	assert.That(t, err).Nil()
	defer resp.Body.Close()
	assert.That(t, resp.Header.Get("Content-Type")).Equal("text/event-stream")
	// The first event arrives while the handler is still sleeping, well
	// before the second is written: the body is streamed, not buffered until
	// the handler returns.
	first := make([]byte, len("data: 1\n"))
	start := time.Now()
	_, err = io.ReadFull(resp.Body, first)
	assert.That(t, err).Nil()
	assert.That(t, time.Since(start) < 200*time.Millisecond).True()
	assert.That(t, string(first)).Equal("data: 1\n")
	rest, err := io.ReadAll(resp.Body)
	assert.That(t, err).Nil()
	assert.That(t, strings.HasSuffix(string(rest), "data: 2\n")).True()
}

func TestMountHandlerWithoutWrite(t *testing.T) {
	base := serve(t, httpsvr.Router{Method: http.MethodGet, Pattern: "/silent", Handler: func(http.ResponseWriter, *http.Request) {}})
	resp, err := http.Get(base + "/silent") //nolint:gosec // the test dials its own server
	assert.That(t, err).Nil()
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	assert.That(t, resp.StatusCode).Equal(http.StatusOK)
	assert.That(t, string(body)).Equal("")
}

func TestMountBadPattern(t *testing.T) {
	err := Mount(server.New(), []httpsvr.Router{{Method: http.MethodGet, Pattern: "", Handler: func(http.ResponseWriter, *http.Request) {}}})
	assert.That(t, err).NotNil()
	assert.That(t, strings.Contains(err.Error(), `empty route pattern ""`)).True()
}

func TestColonPattern(t *testing.T) {
	tests := map[string]string{
		"/greet/{name}":         "/greet/:name",
		"/files/{path...}":      "/files/*path",
		"/api/{ver}/users/{id}": "/api/:ver/users/:id",
	}
	for in, want := range tests {
		assert.String(t, colonPattern(in)).Equal(want)
	}
}
