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
// or debug output is the application's RegisterFunc's to mount.
var serverTag = log.RegisterAppTag("gin", "server")

// RegisterFunc registers the application's services on one server. It is
// required for any configured server: a server bean is built around it, and a
// configuration that declares servers without one fails at startup rather than
// being silently skipped.
//
// It is called once per ${spring.gin.<name>} entry, and name is that entry's
// name. Which bean an entry uses is explicit config, never a naming
// convention: the entry's ${register-func} key names it, and an empty key means
// the single RegisterFunc bean in the container (an error once several are
// registered). A single bean therefore serves every server when its function
// dispatches on the name it is handed:
//
//	gs.Provide(func(repo *Repo) StarterGin.RegisterFunc {
//		return func(name string, s *StarterGin.Server) error {
//			e := s.Engine()
//			e.GET("/greet", func(c *gin.Context) { c.JSON(200, repo.Greet()) })
//			return nil
//		}
//	})
//
// The engine is mutable, so routes, middleware and engine tuning all live in
// the register function; the starter owns the listener, timeouts and TLS, which
// come from [Config].
type RegisterFunc func(name string, s *Server) error

// Server adapts a Gin engine to the Go-Spring server lifecycle. It owns a
// standard http.Server so it can serve either plaintext HTTP or, when a TLS
// config is set, HTTPS.
type Server struct {
	name string
	addr string
	e    *gin.Engine
	svr  *http.Server
	// tlsConf is the prebuilt server-side TLS config, nil for plaintext HTTP.
	tlsConf *tls.Config
}

var _ gs.Server = (*Server)(nil)

// newServer builds the standard assembly from c — a bare engine, an http.Server
// configured key by key from Config, and a server-side TLS config when
// requested — hands it to the application's [RegisterFunc], and returns it
// ready to serve.
//
// A misconfigured TLS block or an error from [RegisterFunc] is a construction
// error, so a bad configuration or a failing registration stops startup instead
// of surfacing on the first request.
func newServer(name string, c Config, r RegisterFunc) (*Server, error) {
	e := gin.New()
	var tlsConf *tls.Config
	if c.TLS.Enabled {
		var err error
		tlsConf, err = c.TLS.BuildServer()
		if err != nil {
			return nil, errutil.Explain(err, "gin: build TLS")
		}
	}
	// No separate header-timeout config: read-header time reuses ReadTimeout
	// (also bounds slowloris-style slow-header attacks).
	svr := &Server{
		name: name,
		addr: c.Addr,
		e:    e,
		svr: &http.Server{
			Addr:              c.Addr,
			Handler:           e,
			ReadTimeout:       c.ReadTimeout,
			ReadHeaderTimeout: c.ReadTimeout,
			WriteTimeout:      c.WriteTimeout,
			IdleTimeout:       c.IdleTimeout,
		},
		tlsConf: tlsConf,
	}
	if err := r(name, svr); err != nil {
		return nil, errutil.Explain(err, "gin: register routes on server %q", name)
	}

	// Diagnostic only: Run logs the serving start at info, but a startup that
	// fails while wiring a later server never gets there, and this line then
	// shows what was already built.
	log.Debug(context.Background(), serverTag, "gin server constructed", func() []log.Field {
		return []log.Field{
			log.String("name", name),
			log.String("addr", c.Addr),
			log.String("register-func", c.RegisterFunc),
		}
	})

	return svr, nil
}

// Engine returns the native engine, for mounting routes, middleware and
// per-engine tuning inside a [RegisterFunc].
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
