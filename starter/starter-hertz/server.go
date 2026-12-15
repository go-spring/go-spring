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

package StarterHertz

import (
	"context"
	"sync/atomic"

	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/cloudwego/hertz/pkg/common/config"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/errutil"
)

// serverTag tags this starter's own lifecycle logs, so they can be routed and
// filtered apart from the application's events.
var serverTag = log.RegisterAppTag("hertz", "server")

// RegisterFunc registers the application's routes and middleware on this
// server's engine, after the starter has built the standard assembly and
// before it serves. It is required for any configured server: a server bean is
// built around it, and a configuration that declares servers without one fails
// at startup rather than being silently skipped.
//
// It is called once per ${spring.hertz.<name>} entry, and name is that entry's
// name. Which bean an entry uses is explicit config, never a naming
// convention: the entry's ${register-func} key names it, and an empty key means
// the single RegisterFunc bean in the container (an error once several are
// registered). A single bean therefore serves every server when its function
// dispatches on the name it is handed:
//
//	gs.Provide(func(repo *Repo) StarterHertz.RegisterFunc {
//		return func(name string, s *StarterHertz.Server) error {
//			s.Hertz().GET("/greet", greet)
//			return nil
//		}
//	})
//
// The engine is mutable, so routes, middleware and engine tuning all live in
// the register function; the starter owns the listener, timeouts and TLS, which
// come from [Config].
type RegisterFunc func(name string, s *Server) error

// Server adapts a Hertz engine to the Go-Spring server lifecycle. The engine
// owns its listener and serves either plaintext HTTP or, when built with TLS,
// HTTPS.
type Server struct {
	name string
	addr string
	h    *server.Hertz
	// stopped is set by Stop. The engine reports its own listener being closed
	// by Shutdown as an accept error out of Run; the flag tells Run that this
	// is the normal end of a server rather than a failure.
	stopped atomic.Bool
}

var _ gs.Server = (*Server)(nil)

// NewServer builds the standard assembly from c — a bare engine configured
// with the address, timeouts and (when requested) a server-side TLS config —
// hands it to the application's [RegisterFunc], and returns it ready to serve.
//
// A misconfigured TLS block or an error from [RegisterFunc] is a construction
// error, so a bad configuration or a failing registration stops startup instead
// of surfacing on the first request.
func NewServer(name string, c Config, r RegisterFunc) (*Server, error) {
	opts := []config.Option{
		server.WithHostPorts(c.Addr),
		server.WithReadTimeout(c.ReadTimeout),
		server.WithWriteTimeout(c.WriteTimeout),
		server.WithIdleTimeout(c.IdleTimeout),
	}
	if c.TLS.Enabled {
		tlsCfg, err := c.TLS.BuildServer()
		if err != nil {
			return nil, errutil.Explain(err, "hertz: build TLS")
		}
		opts = append(opts, server.WithTLS(tlsCfg))
	}
	svr := &Server{name: name, addr: c.Addr, h: server.New(opts...)}
	if err := r(name, svr); err != nil {
		return nil, errutil.Explain(err, "hertz: register routes on server %q", name)
	}

	// Diagnostic only: Run logs the serving start at info, but a startup that
	// fails while wiring a later server never gets there, and this line then
	// shows what was already built.
	log.Debug(context.Background(), serverTag, "hertz server constructed", func() []log.Field {
		return []log.Field{
			log.String("name", name),
			log.String("addr", c.Addr),
			log.String("register-func", c.RegisterFunc),
		}
	})
	return svr, nil
}

// Hertz returns the native engine, for mounting routes, middleware and
// per-engine tuning inside a [RegisterFunc].
func (s *Server) Hertz() *server.Hertz { return s.h }

// Run serves after Go-Spring signals readiness and blocks until the engine
// stops. The engine binds its port here, not at construction, and an address
// it cannot listen on is reported by a panic out of Run rather than by an
// error; Go-Spring's runtime recovers it and shuts the application down.
func (s *Server) Run(ctx context.Context, sig gs.ReadySignal) error {
	<-sig.TriggerAndWait()

	log.Info(ctx, serverTag, "hertz server starting",
		log.String("name", s.name), log.String("addr", s.addr))

	if err := s.h.Run(); err != nil {
		if s.stopped.Load() {
			log.Debug(ctx, serverTag, "hertz server stopped", func() []log.Field {
				return []log.Field{log.String("name", s.name), log.String("addr", s.addr)}
			})
			return nil
		}
		log.Error(ctx, serverTag, err, "hertz server failed")
		return errutil.Explain(err, "hertz: serve server %q", s.name)
	}
	log.Debug(ctx, serverTag, "hertz server stopped", func() []log.Field {
		return []log.Field{log.String("name", s.name), log.String("addr", s.addr)}
	})
	return nil
}

// Stop gracefully shuts the Hertz engine down, propagating ctx into the
// engine's context-aware Shutdown so the drain rides the shutdown context.
// An error from Run after this point is the listener closing, not a failure:
// Run returns nil for it.
func (s *Server) Stop(ctx context.Context) error {
	log.Info(ctx, serverTag, "hertz server shutting down",
		log.String("name", s.name), log.String("addr", s.addr))
	s.stopped.Store(true)
	return s.h.Shutdown(ctx)
}
