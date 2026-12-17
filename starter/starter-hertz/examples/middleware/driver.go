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
	"os"

	"github.com/cloudwego/hertz/pkg/app"
	StarterHertz "go-spring.org/starter-hertz"
)

// apiDriver is the application's Driver: the standard assembly the bundled
// DefaultDriver builds, then this example's routes and middleware on the live
// engine. It is a bean, so a real application's driver would inject whatever
// its routes need here.
type apiDriver struct{}

func (apiDriver) CreateServer(ctx context.Context, name string, c StarterHertz.Config) (*StarterHertz.Server, error) {
	s, err := StarterHertz.DefaultDriver{}.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	h := s.Hertz()

	// Engine-level middleware runs for every route, in this order.
	// The access log is outermost ON PURPOSE. A panic unwinds the call
	// stack, skipping every middleware's code after its Next() call,
	// so a logger placed inside recovery never writes its line for a
	// request that panicked. With recovery inside the logger, the
	// panic is turned into a 500 response and the chain returns
	// normally, and the log records that 500.
	h.Use(accessLog(os.Stdout), recovery())

	// Group-level middleware runs only for the group's routes: the
	// CORS policy is scoped to /api, so a route mounted elsewhere
	// would carry no CORS headers at all.
	api := h.Group("/api", requestID(), cors())
	api.GET("/greet", func(_ context.Context, c *app.RequestContext) {
		c.JSON(http.StatusOK, map[string]string{"message": "Hi, " + c.Query("name")})
	})
	api.GET("/panic", func(_ context.Context, c *app.RequestContext) {
		panic("a handler failed")
	})
	// cors() answers the preflight itself; the route only exists so
	// the OPTIONS request reaches the group's middleware chain.
	api.OPTIONS("/*path", func(_ context.Context, c *app.RequestContext) {
		c.Status(http.StatusNoContent)
	})
	return s, nil
}
