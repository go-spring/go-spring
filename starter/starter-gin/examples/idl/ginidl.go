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
	"strings"

	"github.com/gin-gonic/gin"
	"go-spring.org/gs-http-gen/lib/pathidl"
	"go-spring.org/stdlib/httpsvr"
)

// ctxKey is where the *gin.Context of the current request is kept on the
// request's context, so newRequestContext can find it again: the generated
// handlers build their RequestContext from the (http.Request, ResponseWriter)
// pair they were handed, not from gin.
type ctxKey struct{}

// ginRequestContext adapts a *gin.Context to httpsvr.RequestContext, the
// framework-agnostic view the generated handlers read path values through.
type ginRequestContext struct {
	c *gin.Context
}

var _ httpsvr.RequestContext = (*ginRequestContext)(nil)

// newRequestContext is the httpsvr.NewRequestContext the generated Routers
// take: it recovers the gin context the mount stored on the request.
func newRequestContext(r *http.Request, _ http.ResponseWriter) httpsvr.RequestContext {
	return &ginRequestContext{c: r.Context().Value(ctxKey{}).(*gin.Context)}
}

func (rc *ginRequestContext) Request() *http.Request              { return rc.c.Request }
func (rc *ginRequestContext) ResponseWriter() http.ResponseWriter { return rc.c.Writer }

// PathValue returns a path parameter by the name the IDL used.
func (rc *ginRequestContext) PathValue(name string) string { return rc.c.Param(name) }

// mountRouters registers the generated routers on the engine. This is the only
// framework-specific piece of the IDL path: a path pattern translation and a
// per-route closure that hands the generated handler gin's writer and a
// request carrying the gin context.
func mountRouters(e *gin.Engine, routers []httpsvr.Router) {
	for _, r := range routers {
		e.Handle(r.Method, toGinPath(r.Pattern), func(c *gin.Context) {
			ctx := context.WithValue(c.Request.Context(), ctxKey{}, c)
			r.Handler(c.Writer, c.Request.WithContext(ctx))
		})
	}
}

// toGinPath converts a pathidl pattern into gin's routing syntax:
// /greet/{name} -> /greet/:name, /files/{*path} -> /files/*path.
func toGinPath(pattern string) string {
	path, err := pathidl.Parse(pattern)
	if err != nil {
		panic(err)
	}
	var sb strings.Builder
	for _, s := range path {
		sb.WriteString("/")
		switch s.Type {
		case pathidl.Static:
			sb.WriteString(s.Value)
		case pathidl.Param:
			sb.WriteString(":")
			sb.WriteString(s.Value)
		case pathidl.Wildcard:
			sb.WriteString("*")
			sb.WriteString(s.Value)
		}
	}
	return sb.String()
}
