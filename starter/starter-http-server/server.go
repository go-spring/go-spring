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

package StarterHTTPServer

import (
	"context"
	"crypto/tls"
	"net"
	"net/http"

	"go-spring.org/log"
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/errutil"
)

// serverTag tags this starter's own lifecycle logs, so they can be routed and
// filtered apart from the application's events.
var serverTag = log.RegisterAppTag("http", "server")

// Server adapts a net/http server to the Go-Spring server lifecycle. It owns a
// standard http.Server over a ServeMux, so it can serve either plaintext HTTP
// or, when a TLS config is set, HTTPS. A [Driver] builds it and returns it
// ready to serve; the standard assembly is [DefaultDriver.CreateServer].
type Server struct {
	name    string
	addr    string
	mux     *http.ServeMux
	svr     *http.Server
	tlsConf *tls.Config
}

// NewServer wraps a ServeMux and the *http.Server that serves it in the
// Go-Spring server lifecycle — the building block of the REPLACE shape of
// [Driver], and what [DefaultDriver.CreateServer] uses once the standard
// assembly is built. A driver that builds its own *http.Server or a wrapped
// listener calls it with what it built; Run binds svr.Addr and serves svr,
// Stop shuts it down. A nil tlsConf means plaintext HTTP.
func NewServer(name string, mux *http.ServeMux, svr *http.Server, tlsConf *tls.Config) *Server {
	return &Server{name: name, addr: svr.Addr, mux: mux, svr: svr, tlsConf: tlsConf}
}

// ServeMux returns the native mux, for registering handlers inside a [Driver]
// with the usual Handle/HandleFunc.
func (s *Server) ServeMux() *http.ServeMux { return s.mux }

// Run binds the listener immediately and starts serving after Go-Spring signals
// readiness. When TLS is configured it serves HTTPS via tls.NewListener with
// the prebuilt server config.
func (s *Server) Run(ctx context.Context, sig gs.ReadySignal) error {
	ln, err := net.Listen("tcp", s.addr)
	if err != nil {
		return errutil.Explain(err, "http: listen on %s", s.addr)
	}
	<-sig.TriggerAndWait()

	log.Info(ctx, serverTag, "http server starting",
		log.String("name", s.name), log.String("addr", s.addr))
	if s.tlsConf != nil {
		err = s.svr.Serve(tls.NewListener(ln, s.tlsConf))
	} else {
		err = s.svr.Serve(ln)
	}
	if errutil.IsServerClosed(err) {
		log.Debug(ctx, serverTag, "http server stopped", nil)
		return nil
	}
	if err != nil {
		log.Error(ctx, serverTag, err, "http server failed")
	}
	return errutil.Explain(err, "http: serve server %q", s.name)
}

// Stop gracefully shuts the HTTP server down with the given context, allowing
// in-flight requests to complete.
func (s *Server) Stop(ctx context.Context) error {
	log.Info(ctx, serverTag, "http server shutting down",
		log.String("name", s.name), log.String("addr", s.addr))
	return s.svr.Shutdown(ctx)
}
