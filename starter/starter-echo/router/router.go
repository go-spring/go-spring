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

// Package router mounts the routers gs-http-gen produces on an echo server. Echo
// is a net/http server, so mounting is a path pattern translation and a
// handler that hands each generated handler the raw response writer and a
// request carrying the echo context, which NewRequestContext reads the path
// parameters through.
package router

import (
	"context"
	"net/http"
	"strings"

	"go-spring.org/stdlib/errutil"

	"github.com/labstack/echo/v4"
	"go-spring.org/stdlib/httpsvr"
)

// ctxKey is how Mount hands the echo context to NewRequestContext: through the
// request's context, which is the only thing a router handler receives.
type ctxKey struct{}

// echoRequestContext adapts an echo request to httpsvr.RequestContext, the
// framework-agnostic view the generated handlers read path values through.
type echoRequestContext struct {
	c echo.Context
}

var _ httpsvr.RequestContext = (*echoRequestContext)(nil)

// NewRequestContext is the httpsvr.NewRequestContext the generated Routers
// take: it recovers the echo context Mount stored on the request.
func NewRequestContext(r *http.Request, _ http.ResponseWriter) httpsvr.RequestContext {
	c := r.Context().Value(ctxKey{}).(echo.Context)
	return &echoRequestContext{c: c}
}

func (rc *echoRequestContext) Request() *http.Request              { return rc.c.Request() }
func (rc *echoRequestContext) ResponseWriter() http.ResponseWriter { return rc.c.Response().Writer }
func (rc *echoRequestContext) PathValue(name string) string        { return rc.c.Param(name) }

// Mount registers the generated routers on the server. The generated code
// writes to the writer it is handed, so that is echo's raw response writer:
// what it writes is exactly what goes on the wire.
func Mount(e *echo.Echo, routers []httpsvr.Router) error {
	for _, r := range routers {
		if r.Pattern == "" {
			return errutil.Explain(nil, "empty route pattern %q", r.Pattern)
		}
		pattern := colonPattern(r.Pattern)
		e.Add(r.Method, pattern, func(c echo.Context) error {
			req := c.Request()
			ctx := context.WithValue(req.Context(), ctxKey{}, c)
			r.Handler(c.Response().Writer, req.WithContext(ctx))
			return nil
		})
	}
	return nil
}

// colonPattern converts the generated brace-style pattern into the colon style
// gin, echo and hertz route on: /greet/{name} -> /greet/:name,
// /files/{path...} -> /files/*path.
func colonPattern(pattern string) string {
	var sb strings.Builder
	for {
		i := strings.IndexByte(pattern, '{')
		if i < 0 {
			sb.WriteString(pattern)
			return sb.String()
		}
		sb.WriteString(pattern[:i])
		j := strings.IndexByte(pattern[i:], '}')
		if j < 0 {
			sb.WriteString(pattern[i:])
			return sb.String()
		}
		name := pattern[i+1 : i+j]
		if strings.HasSuffix(name, "...") {
			sb.WriteString("*")
			sb.WriteString(strings.TrimSuffix(name, "..."))
		} else {
			sb.WriteString(":")
			sb.WriteString(name)
		}
		pattern = pattern[i+j+1:]
	}
}
