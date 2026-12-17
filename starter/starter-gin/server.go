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
	"context"
	"crypto/tls"
	"net"
	"net/http"

	"github.com/gin-gonic/gin"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/errutil"
)

// serverTag tags this starter's own lifecycle logs, so they can be routed and
// filtered apart from the application's events. Gin itself has no logger to
// bridge: the starter builds a bare gin.New() engine, and engine-level logging
// or debug output is the application's Driver's to mount.
var serverTag = log.RegisterAppTag("gin", "server")

// Server adapts a Gin engine to the Go-Spring server lifecycle. It owns a
// standard http.Server so it can serve either plaintext HTTP or, when a TLS
// config is set, HTTPS. A [Driver] builds it and returns it ready to serve;
// the standard assembly is [DefaultDriver.CreateServer].
type Server struct {
	name    string
	addr    string
	e       *gin.Engine
	svr     *http.Server
	tlsConf *tls.Config
}

// NewServer wraps an engine and the *http.Server that serves it in the
// Go-Spring server lifecycle — the building block of the REPLACE shape of
// [Driver], and what [DefaultDriver.CreateServer] uses once the standard
// assembly is built. A driver that builds its own engine, its own *http.Server
// or a wrapped listener calls it with what it built; Run binds svr.Addr and
// serves svr, Stop shuts it down. A nil tlsConf means plaintext HTTP.
func NewServer(name string, e *gin.Engine, svr *http.Server, tlsConf *tls.Config) *Server {
	return &Server{name: name, addr: svr.Addr, e: e, svr: svr, tlsConf: tlsConf}
}

// Engine returns the native engine, for mounting routes, middleware and
// per-engine tuning inside a [Driver].
func (s *Server) Engine() *gin.Engine { return s.e }

// Run binds the listener immediately (a port conflict fails at startup) and
// starts serving after Go-Spring signals readiness. When TLS is configured it
// serves HTTPS via tls.NewListener with the prebuilt server config.
func (s *Server) Run(ctx context.Context, sig gs.ReadySignal) error {
	ln, err := net.Listen("tcp", s.addr)
	if err != nil {
		return errutil.Explain(err, "gin: listen on %s", s.addr)
	}
	<-sig.TriggerAndWait()

	log.Info(ctx, serverTag, "gin server starting",
		log.String("name", s.name), log.String("addr", s.addr))

	if s.tlsConf != nil {
		err = s.svr.Serve(tls.NewListener(ln, s.tlsConf))
	} else {
		err = s.svr.Serve(ln)
	}
	if errutil.IsServerClosed(err) {
		// Stop already logged the shutdown at info; the listener is closed here.
		return nil
	}
	log.Error(ctx, serverTag, err, "gin server failed",
		log.String("name", s.name), log.String("addr", s.addr))
	return errutil.Explain(err, "gin: serve server %q", s.name)
}

// Stop gracefully shuts the HTTP server down with the given context, allowing
// in-flight requests to complete.
func (s *Server) Stop(ctx context.Context) error {
	log.Info(ctx, serverTag, "gin server shutting down",
		log.String("name", s.name), log.String("addr", s.addr))
	return s.svr.Shutdown(ctx)
}
