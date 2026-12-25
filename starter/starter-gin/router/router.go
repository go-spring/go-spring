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

// Package router mounts the routers gs-http-gen produces on a gin engine. Gin is
// a net/http server, so mounting is a path pattern translation and a closure
// that hands each generated handler gin's writer and a request carrying the
// gin context, which NewRequestContext reads the path parameters through.

package router

import (
	"context"
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"
	"go-spring.org/gs-http-gen/lib/pathidl"
	"go-spring.org/stdlib/httpsvr"
)

// ctxKey is how Mount hands the gin context to NewRequestContext: through
// the request's context, which is the only thing a router handler receives.
type ctxKey struct{}

// ginRequestContext adapts a *gin.Context to httpsvr.RequestContext, the
// framework-agnostic view the generated handlers read path values through.
type ginRequestContext struct {
	c *gin.Context
}

var _ httpsvr.RequestContext = (*ginRequestContext)(nil)

// NewRequestContext is the httpsvr.NewRequestContext the generated Routers
// take: it recovers the gin context Mount stored on the request.
func NewRequestContext(r *http.Request, _ http.ResponseWriter) httpsvr.RequestContext {
	c := r.Context().Value(ctxKey{}).(*gin.Context)
	return &ginRequestContext{c: c}
}

func (rc *ginRequestContext) Request() *http.Request              { return rc.c.Request }
func (rc *ginRequestContext) ResponseWriter() http.ResponseWriter { return rc.c.Writer }
func (rc *ginRequestContext) PathValue(name string) string        { return rc.c.Param(name) }

// Mount registers the generated routers on the engine.
func Mount(e *gin.Engine, routers []httpsvr.Router) error {
	for _, r := range routers {
		pattern, err := pathidl.ToColonPath(r.Pattern)
		if err != nil {
			return fmt.Errorf("convert pattern %q: %w", r.Pattern, err)
		}
		e.Handle(r.Method, pattern, func(c *gin.Context) {
			req := c.Request
			ctx := context.WithValue(req.Context(), ctxKey{}, c)
			r.Handler(c.Writer, req.WithContext(ctx))
		})
	}
	return nil
}
