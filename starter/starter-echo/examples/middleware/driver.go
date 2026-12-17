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

package main

import (
	"context"
	"net/http"

	"github.com/labstack/echo/v4"
	StarterEcho "go-spring.org/starter-echo"
)

// apiDriver is the application's Driver: the standard assembly the bundled
// DefaultDriver builds, then this example's routes and middleware on the live
// engine. It is a bean, so a real application's driver would inject whatever
// its routes need here.
type apiDriver struct{}

func (apiDriver) CreateServer(ctx context.Context, name string, c StarterEcho.Config) (*StarterEcho.Server, error) {
	s, err := StarterEcho.DefaultDriver{}.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	e := s.Echo()

	// Recovery: echo does not recover a panicking handler — net/http
	// recovers it per connection and closes it — so the application
	// supplies the recovering middleware. It turns the panic into an
	// error and hands it straight to HTTPErrorHandler, which owns the
	// shape of the answer: every plain error becomes one JSON body, and
	// an echo.HTTPError keeps the status its handler chose. Answering
	// here rather than returning the error keeps the answer inside the
	// middleware chain, so the access log sees the real status.
	e.HTTPErrorHandler = jsonErrorHandler

	// Middleware run in the order they are added: the request ID is
	// assigned first so the access log can name the request, and the
	// access log wraps recovery so a request that ends in a panic is
	// still logged, with its final status.
	e.Use(requestID, accessLog, recovery)

	api := e.Group("/api", cors())
	api.OPTIONS("/greet", noContent)
	api.OPTIONS("/panic", noContent)
	api.GET("/greet", func(c echo.Context) error {
		return c.JSON(http.StatusOK, map[string]string{
			"message":    "Hi, " + c.QueryParam("name"),
			"request_id": c.Request().Header.Get(requestIDHeader),
		})
	})
	api.GET("/panic", func(c echo.Context) error {
		panic("a handler that gives up")
	})
	return s, nil
}
