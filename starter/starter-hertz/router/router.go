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

// Package router mounts the routers gs-http-gen produces on a hertz engine. The
// generated routers are plain net/http handlers; hertz's adaptor runs them
// inside a hertz handler and streams what they write straight to the
// connection, so a server-sent event reaches the client when it is produced.

package router

import (
	"context"
	"fmt"
	"net/http"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/cloudwego/hertz/pkg/common/adaptor"
	"go-spring.org/gs-http-gen/lib/pathidl"
	"go-spring.org/stdlib/httpsvr"
)

// ctxKey is how Mount hands the hertz context to NewRequestContext: through
// the request's context, which is the only thing the generated handler gets.
type ctxKey struct{}

// hertzRequestContext adapts a hertz request to httpsvr.RequestContext, the
// framework-agnostic view the generated handlers read path values through.
type hertzRequestContext struct {
	c   *app.RequestContext
	req *http.Request
	w   http.ResponseWriter
}

var _ httpsvr.RequestContext = (*hertzRequestContext)(nil)

// NewRequestContext is the httpsvr.NewRequestContext the generated Routers
// take: it recovers the hertz context Mount stored on the request.
func NewRequestContext(r *http.Request, w http.ResponseWriter) httpsvr.RequestContext {
	return &hertzRequestContext{
		c:   r.Context().Value(ctxKey{}).(*app.RequestContext),
		req: r,
		w:   w,
	}
}

func (rc *hertzRequestContext) Request() *http.Request              { return rc.req }
func (rc *hertzRequestContext) ResponseWriter() http.ResponseWriter { return rc.w }
func (rc *hertzRequestContext) PathValue(name string) string        { return rc.c.Params.ByName(name) }

// Mount registers the generated routers on the engine: a path pattern
// translation, and a per-route closure that hands each generated handler the
// net/http request and writer hertz's adaptor builds for it.
func Mount(h *server.Hertz, routers []httpsvr.Router) error {
	for _, r := range routers {
		pattern, err := pathidl.ToColonPath(r.Pattern)
		if err != nil {
			return fmt.Errorf("convert pattern %q: %w", r.Pattern, err)
		}
		h.Handle(r.Method, pattern, func(ctx context.Context, c *app.RequestContext) {
			// The adaptor runs the handler synchronously, so c and its params
			// outlive it; nothing of hertz is kept afterwards.
			handler := http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				ctx := context.WithValue(req.Context(), ctxKey{}, c)
				r.Handler(w, req.WithContext(ctx))
			})
			adaptor.HertzHandler(handler)(ctx, c)
		})
	}
	return nil
}
