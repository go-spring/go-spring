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
	"bytes"
	"context"
	"io"
	"net/http"
	"strings"
	"sync"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/cloudwego/hertz/pkg/route/param"
	"go-spring.org/gs-http-gen/lib/pathidl"
	"go-spring.org/stdlib/httpsvr"
)

// This file is the only framework-specific piece of the IDL path on hertz.
// The generated routers are plain net/http handlers, and hertz is not a
// net/http server: its RequestContext wraps a protocol.Request, for which
// hertz offers no *http.Request. So the bridge goes both ways —
//
//   - toHTTPRequest rebuilds the *http.Request the generated handlers read
//     (method, URI, headers, body) from the hertz context;
//   - hertzResponseWriter is the http.ResponseWriter they write through, and
//     it feeds a pipe whose read end is set as the response body stream.
//
// The pipe is what makes streaming work: a write on the handler's side is
// forwarded as hertz reads it, so a server-sent event reaches the client when
// it is produced, not with the rest of the response.

// ctxKey is where the httpsvr.RequestContext of the current request is kept
// on the request's context, so newRequestContext can find it again: the
// generated handlers build their RequestContext from the (http.Request,
// ResponseWriter) pair they were handed, not from hertz.
type ctxKey struct{}

// hertzRequestContext adapts a hertz request to httpsvr.RequestContext, the
// framework-agnostic view the generated handlers read path values through.
// The params are a copy: hertz recycles its RequestContext once the response
// is written, and a streamed response outlives the hertz handler.
type hertzRequestContext struct {
	req    *http.Request
	w      http.ResponseWriter
	params param.Params
}

var _ httpsvr.RequestContext = (*hertzRequestContext)(nil)

// newRequestContext is the httpsvr.NewRequestContext the generated Routers
// take: it recovers the hertz request the mount stored on the request.
func newRequestContext(r *http.Request, w http.ResponseWriter) httpsvr.RequestContext {
	rc := r.Context().Value(ctxKey{}).(*hertzRequestContext)
	rc.req, rc.w = r, w
	return rc
}

func (rc *hertzRequestContext) Request() *http.Request              { return rc.req }
func (rc *hertzRequestContext) ResponseWriter() http.ResponseWriter { return rc.w }

// PathValue returns a path parameter by the name the IDL used.
func (rc *hertzRequestContext) PathValue(name string) string {
	for _, p := range rc.params {
		if p.Key == name {
			return p.Value
		}
	}
	return ""
}

// mountRouters registers the generated routers on the engine: a path pattern
// translation, and a per-route closure that rebuilds the request, bridges the
// response through a pipe, and runs the generated handler on the other side
// of it.
func mountRouters(h *server.Hertz, routers []httpsvr.Router) {
	for _, r := range routers {
		h.Handle(r.Method, toHertzPath(r.Pattern), func(ctx context.Context, c *app.RequestContext) {
			req, cancel, err := toHTTPRequest(ctx, c)
			if err != nil {
				c.JSON(http.StatusInternalServerError, map[string]string{"error": err.Error()})
				return
			}
			w := newHertzResponseWriter(c)
			// The handler runs beside the hertz handler, not inside it: it
			// writes into the pipe, and hertz forwards what it reads.
			go func() {
				defer func() {
					w.finish()
					_ = w.pw.Close()
				}()
				r.Handler(w, req)
			}()
			// Hertz serializes the response header once this handler
			// returns, so return only once the handler has committed its
			// status and headers (or finished without writing).
			<-w.committed
			c.SetBodyStream(&responseStream{Reader: w.pr, writer: w.pw, cancel: cancel}, -1)
		})
	}
}

// toHTTPRequest rebuilds the *http.Request the generated handlers expect:
// method, request URI, host, headers and body, with the RequestContext stored
// on its context. The returned cancel is called when the client goes away,
// which is what stops a streaming handler.
func toHTTPRequest(ctx context.Context, c *app.RequestContext) (*http.Request, context.CancelFunc, error) {
	uri := string(c.Request.URI().RequestURI())
	scheme := string(c.Request.URI().Scheme())
	if scheme == "" {
		scheme = "http"
	}
	var body io.Reader
	if c.Request.IsBodyStream() {
		body = c.Request.BodyStream()
	} else if b := c.Request.Body(); len(b) > 0 {
		// A copy: hertz recycles the request's buffers after the response.
		body = bytes.NewReader(append([]byte(nil), b...))
	}
	req, err := http.NewRequest(string(c.Request.Method()), scheme+"://"+string(c.Request.Host())+uri, body)
	if err != nil {
		return nil, nil, err
	}
	req.RequestURI = uri
	req.Proto, req.ProtoMajor, req.ProtoMinor = "HTTP/1.1", 1, 1
	c.Request.Header.VisitAll(func(k, v []byte) { req.Header.Set(string(k), string(v)) })

	// The hertz handler returns while a stream is still being written, and
	// its context may be cancelled then; the generated handler owns its own.
	reqCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	reqCtx = context.WithValue(reqCtx, ctxKey{}, &hertzRequestContext{
		params: append(param.Params(nil), c.Params...),
	})
	return req.WithContext(reqCtx), cancel, nil
}

// hertzResponseWriter is the http.ResponseWriter the generated handlers write
// through. Headers are held until the first write, then copied onto the
// hertz response together with the status — before the hertz handler returns,
// which is when hertz serializes them. The body goes into the pipe.
type hertzResponseWriter struct {
	c         *app.RequestContext
	pr        *io.PipeReader
	pw        *io.PipeWriter
	hdr       http.Header
	committed chan struct{}
	once      sync.Once
}

var _ http.ResponseWriter = (*hertzResponseWriter)(nil)
var _ http.Flusher = (*hertzResponseWriter)(nil)

func newHertzResponseWriter(c *app.RequestContext) *hertzResponseWriter {
	pr, pw := io.Pipe()
	return &hertzResponseWriter{c: c, pr: pr, pw: pw, hdr: make(http.Header), committed: make(chan struct{})}
}

func (w *hertzResponseWriter) Header() http.Header { return w.hdr }

func (w *hertzResponseWriter) WriteHeader(status int) {
	w.once.Do(func() {
		for k, vv := range w.hdr {
			for i, v := range vv {
				if i == 0 {
					w.c.Response.Header.Set(k, v)
				} else {
					w.c.Response.Header.Add(k, v)
				}
			}
		}
		w.c.SetStatusCode(status)
		close(w.committed)
	})
}

func (w *hertzResponseWriter) Write(p []byte) (int, error) {
	w.WriteHeader(http.StatusOK)
	return w.pw.Write(p)
}

// Flush is a no-op: every write is already forwarded as soon as hertz reads
// it, which is all a flush can promise here.
func (w *hertzResponseWriter) Flush() {}

// finish commits a handler that returned without writing anything, as a 200
// with an empty body.
func (w *hertzResponseWriter) finish() { w.WriteHeader(http.StatusOK) }

// responseStream is the pipe's read end set as the response body stream.
// Hertz closes it when the response is done or the client is gone; closing it
// closes the write end too and cancels the handler's context, so a handler
// still streaming stops instead of blocking on a write nobody reads.
type responseStream struct {
	io.Reader
	writer *io.PipeWriter
	cancel context.CancelFunc
}

func (s *responseStream) Close() error {
	_ = s.writer.Close()
	s.cancel()
	return nil
}

// toHertzPath converts a pathidl pattern into hertz's routing syntax:
// /greet/{name} -> /greet/:name, /files/{*path} -> /files/*path.
func toHertzPath(pattern string) string {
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
