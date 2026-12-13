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

// RegisterFunc registers the application's routes and middleware on this
// server's engine, after the starter has built the standard assembly and
// before it serves. It is the switch that creates the server beans: without
// one there is nothing to serve, so the starter registers no gs.Server at all.
//
// It is called once per ${spring.echo.<name>} entry, and name is that entry's
// name. Which bean an entry uses is explicit config, never a naming
// convention: the entry's ${register-func} key names it, and an empty key means
// the single RegisterFunc bean in the container (an error once several are
// registered). A single bean therefore serves every instance when its function
// dispatches on the name it is handed:
//
//	gs.Provide(func(repo *Repo) StarterEcho.RegisterFunc {
//		return func(name string, s *StarterEcho.Server) error {
//			s.Echo().GET("/greet", func(c echo.Context) error { return c.String(200, repo.Greet()) })
//			return nil
//		}
//	})
//
// The engine is mutable, so routes, middleware and engine tuning all live in
// the register function; the starter owns the listener, timeouts and TLS, which
// come from [Config].
type RegisterFunc func(name string, s *Server) error

// Server adapts an Echo engine to the Go-Spring server lifecycle. It owns a
// standard http.Server so it can serve either plaintext HTTP or, when a TLS
// config is set, HTTPS.
type Server struct {
	e       *echo.Echo
	svr     *http.Server
	tlsConf *tls.Config
}

// NewServer builds the standard assembly from c — a bare engine, an http.Server
// configured key by key from Config, and a server-side TLS config when
// requested — hands it to the application's [RegisterFunc], and returns it
// ready to serve.
//
// A misconfigured TLS block or an error from [RegisterFunc] is a construction
// error, so a bad configuration or a failing registration stops startup instead
// of surfacing on the first request.
func NewServer(name string, c Config, r RegisterFunc) (*Server, error) {
	e := echo.New()
	e.HideBanner = true
	var tlsConf *tls.Config
	if c.TLS.Enabled {
		var err error
		tlsConf, err = c.TLS.BuildServer()
		if err != nil {
			return nil, errutil.Explain(err, "echo: build TLS")
		}
	}
	// No separate header-timeout config: read-header time reuses ReadTimeout
	// (also bounds slowloris-style slow-header attacks).
	svr := &Server{
		e: e,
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
		return nil, errutil.Explain(err, "echo: register routes on server %q", name)
	}
	log.Debug(context.Background(), log.TagAppDef, "create echo server success", func() []log.Field {
		return []log.Field{log.String("name", name), log.String("addr", c.Addr)}
	})
	return svr, nil
}

// Echo returns the native engine, for mounting routes, middleware and
// per-engine tuning inside a [RegisterFunc].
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
