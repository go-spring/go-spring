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

	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/cloudwego/hertz/pkg/common/config"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/errutil"
)

// RegisterFunc registers the application's routes and middleware on this
// server's engine, after the starter has built the standard assembly and
// before it serves. It is the switch that creates the server beans: without
// one there is nothing to serve, so the starter registers no gs.Server at all.
//
// It is called once per ${spring.hertz.<name>} entry, and name is that entry's
// name. Which bean an entry uses is explicit config, never a naming
// convention: the entry's ${register-func} key names it, and an empty key means
// the single RegisterFunc bean in the container (an error once several are
// registered). A single bean therefore serves every instance when its function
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
	h *server.Hertz
}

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
	svr := &Server{h: server.New(opts...)}
	if err := r(name, svr); err != nil {
		return nil, errutil.Explain(err, "hertz: register routes on server %q", name)
	}
	log.Debug(context.Background(), log.TagAppDef, "create hertz server success", func() []log.Field {
		return []log.Field{log.String("name", name), log.String("addr", c.Addr)}
	})
	return svr, nil
}

// Hertz returns the native engine, for mounting routes, middleware and
// per-engine tuning inside a [RegisterFunc].
func (s *Server) Hertz() *server.Hertz { return s.h }

// Run starts the Hertz engine after Go-Spring signals readiness. The engine
// binds the port itself, so a port conflict surfaces here rather than at
// construction.
func (s *Server) Run(ctx context.Context, sig gs.ReadySignal) error {
	<-sig.TriggerAndWait()
	log.Info(ctx, log.TagAppDef, "hertz server starting")
	if err := s.h.Run(); err != nil {
		log.Error(ctx, log.TagAppDef, err, "hertz server failed")
		return errutil.Explain(err, "hertz server exited with error")
	}
	return nil
}

// Stop gracefully shuts the Hertz engine down, propagating ctx into the
// engine's context-aware Shutdown so the drain rides the shutdown context.
func (s *Server) Stop(ctx context.Context) error {
	log.Info(ctx, log.TagAppDef, "hertz server shutting down")
	return s.h.Shutdown(ctx)
}
