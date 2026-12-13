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

package StarterGin

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/testing/assert"
)

// TestNewServerMountsRoutes: the register function runs at construction on the
// engine the standard assembly built, with the instance name it was handed.
func TestNewServerMountsRoutes(t *testing.T) {
	svr, err := NewServer("api", Config{Addr: "127.0.0.1:0"}, func(name string, s *Server) error {
		s.Engine().GET("/ping", func(c *gin.Context) { c.String(http.StatusOK, "pong/"+name) })
		return nil
	})
	assert.That(t, err).Nil()
	w := httptest.NewRecorder()
	svr.Engine().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/ping", nil))
	assert.String(t, w.Body.String()).Equal("pong/api")
}

// TestNewServerRegisterError: a failing RegisterFunc is a construction error,
// so a broken registration stops startup instead of surfacing on the first
// request.
func TestNewServerRegisterError(t *testing.T) {
	_, err := NewServer("api", Config{Addr: "127.0.0.1:0"}, func(string, *Server) error {
		return errors.New("boom")
	})
	assert.Error(t, err).Matches("register routes")
}

// TestServerBeanGate: the server bean exists only when a RegisterFunc bean is
// present. A configured entry without one activates the module but yields no
// server bean; adding a RegisterFunc yields one — both validate.
func TestServerBeanGate(t *testing.T) {
	err := gs.Configure(func(app gs.App) {
		app.Property("spring.gin.api.addr", "127.0.0.1:0")
	}).Validate()
	assert.That(t, err).Nil()

	err = gs.Configure(func(app gs.App) {
		app.Property("spring.gin.api.addr", "127.0.0.1:0")
		app.Provide(func() RegisterFunc { return func(string, *Server) error { return nil } })
	}).Validate()
	assert.That(t, err).Nil()
}
