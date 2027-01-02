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
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"
	"go-spring.org/stdlib/httpsvr"
	"go-spring.org/stdlib/testing/assert"
)

// mount builds a server with the routers mounted on it.
func mount(t *testing.T, routers ...httpsvr.Router) *echo.Echo {
	t.Helper()
	e := echo.New()
	e.Logger.SetOutput(io.Discard)
	assert.That(t, Mount(e, routers)).Nil()
	return e
}

func TestMount(t *testing.T) {
	h := mount(t, httpsvr.Router{Method: http.MethodGet, Pattern: "/greet/{name}", Handler: func(w http.ResponseWriter, r *http.Request) {
		rc := NewRequestContext(r, w)
		fmt.Fprint(w, "Hello, "+rc.PathValue("name"))
	}})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/greet/Ada", nil))
	assert.That(t, rec.Code).Equal(http.StatusOK)
	assert.That(t, rec.Body.String()).Equal("Hello, Ada")
}

func TestMountBadPattern(t *testing.T) {
	err := Mount(echo.New(), []httpsvr.Router{{Method: http.MethodGet, Pattern: "", Handler: func(http.ResponseWriter, *http.Request) {}}})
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
