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

package StarterEcho

import (
	"context"
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/labstack/echo/v4"
	"go-spring.org/stdlib/testing/assert"
)

// TestDefaultDriver pins the standard assembly: a bare engine carrying the
// configured routes, an http.Server mapped key by key from Config, and no TLS
// unless the block is enabled.
func TestDefaultDriver(t *testing.T) {
	cfg := Config{Addr: "127.0.0.1:8000", ReadTimeout: time.Second, WriteTimeout: 2 * time.Second, IdleTimeout: 3 * time.Second}
	svr, err := DefaultDriver{}.CreateServer(context.Background(), "api", cfg)
	assert.That(t, err).Nil()
	assert.That(t, svr.tlsConf).Nil()
	assert.That(t, svr.svr.Handler).Equal(svr.Echo())
	assert.String(t, svr.svr.Addr).Equal("127.0.0.1:8000")
	assert.Number(t, svr.svr.ReadTimeout).Equal(time.Second)
	assert.Number(t, svr.svr.ReadHeaderTimeout).Equal(time.Second)
	assert.Number(t, svr.svr.WriteTimeout).Equal(2 * time.Second)
	assert.Number(t, svr.svr.IdleTimeout).Equal(3 * time.Second)
}

// TestDriverAdd is the ADD shape: a driver embeds DefaultDriver and mounts its
// routes on the engine the standard assembly returned.
func TestDriverAdd(t *testing.T) {
	d := struct {
		DefaultDriver
	}{}
	svr, err := d.CreateServer(context.Background(), "api", Config{Addr: "127.0.0.1:0"})
	assert.That(t, err).Nil()
	svr.Echo().GET("/ping", func(c echo.Context) error { return c.String(http.StatusOK, "pong") })
	w := httptest.NewRecorder()
	svr.Echo().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/ping", nil))
	assert.String(t, w.Body.String()).Equal("pong")
}

// TestDriverReplace is the REPLACE shape: a driver builds the engine and the
// http.Server itself and returns them through NewServer; TLS follows tlsConf.
type replaceDriver struct{}

func (replaceDriver) CreateServer(context.Context, string, Config) (*Server, error) {
	e := echo.New()
	e.GET("/ping", func(c echo.Context) error { return c.String(http.StatusOK, "replaced") })
	return NewServer(e, &http.Server{Addr: "127.0.0.1:0", Handler: e, MaxHeaderBytes: 1 << 20}, &tls.Config{}), nil
}

func TestDriverReplace(t *testing.T) {
	var d Driver = replaceDriver{}
	svr, err := d.CreateServer(context.Background(), "api", Config{})
	assert.That(t, err).Nil()
	assert.That(t, svr.tlsConf).NotNil()
	assert.Number(t, svr.svr.MaxHeaderBytes).Equal(1 << 20)
	w := httptest.NewRecorder()
	svr.Echo().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/ping", nil))
	assert.String(t, w.Body.String()).Equal("replaced")
}
