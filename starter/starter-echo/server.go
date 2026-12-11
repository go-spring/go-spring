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

package StarterEcho

import (
	"context"
	"crypto/tls"
	"net"
	"net/http"

	"github.com/labstack/echo/v4"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/errutil"
)

// Server adapts an Echo engine to the Go-Spring server lifecycle. It owns a
// standard http.Server so it can serve either plaintext HTTP or, when a TLS
// config is set, HTTPS.
type Server struct {
	e       *echo.Echo
	svr     *http.Server
	tlsConf *tls.Config
}

// NewServer wraps an assembled engine and http.Server in a [Server]. It is
// how a Driver that REPLACES the standard assembly returns what it built; a
// non-nil tlsConf makes the server serve HTTPS (a CA makes it require client
// certificates).
func NewServer(e *echo.Echo, svr *http.Server, tlsConf *tls.Config) *Server {
	return &Server{e: e, svr: svr, tlsConf: tlsConf}
}

// Echo returns the native engine, for a Driver that mounts routes and
// middleware on the standard assembly.
func (s *Server) Echo() *echo.Echo { return s.e }

// Run binds the listener immediately and starts serving after Go-Spring signals
// readiness. When TLS is configured it serves HTTPS via tls.NewListener with
// the prebuilt server config.
func (s *Server) Run(ctx context.Context, sig gs.ReadySignal) error {
	ln, err := net.Listen("tcp", s.svr.Addr)
	if err != nil {
		return errutil.Explain(err, "failed to listen on %s", s.svr.Addr)
	}
	<-sig.TriggerAndWait()
	// The listening address rides on the context: every line this server logs
	// about its own lifecycle carries it without repeating it.
	ctx = log.WithFields(ctx, log.String("addr", s.svr.Addr))
	log.Info(ctx, log.TagAppDef, "echo server starting", log.String("addr", s.svr.Addr))
	if s.tlsConf != nil {
		err = s.svr.Serve(tls.NewListener(ln, s.tlsConf))
	} else {
		err = s.svr.Serve(ln)
	}
	if errutil.IsServerClosed(err) {
		log.Debug(ctx, log.TagAppDef, "echo server stopped", nil)
		return nil
	}
	if err != nil {
		log.Error(ctx, log.TagAppDef, err, "echo server failed")
	}
	return errutil.Explain(err, "failed to serve on %s", s.svr.Addr)
}

// Stop gracefully shuts the HTTP server down with the given context, allowing
// in-flight requests to complete.
func (s *Server) Stop(ctx context.Context) error {
	log.Info(ctx, log.TagAppDef, "echo server shutting down", log.String("addr", s.svr.Addr))
	return s.svr.Shutdown(ctx)
}
