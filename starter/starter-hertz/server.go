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

// RouterRegister mounts routes and middleware onto the engine the server is
// about to serve. It receives a bare *server.Hertz (no middleware), so the
// application owns the whole chain, recovery included.
type RouterRegister func(h *server.Hertz)

// Server adapts a Hertz engine to the Go-Spring server lifecycle. The engine
// owns its listener and serves either plaintext HTTP or, when TLS is
// configured, HTTPS.
type Server struct {
	h *server.Hertz
}

// NewServer builds a *server.Hertz from cfg, applies reg and wraps it in a
// [Server]. It returns an error when the TLS block is misconfigured, so the
// server fails at construction instead of on the first request.
func NewServer(cfg Config, reg RouterRegister) (*Server, error) {
	opts := []config.Option{
		server.WithHostPorts(cfg.Addr),
		server.WithReadTimeout(cfg.ReadTimeout),
		server.WithWriteTimeout(cfg.WriteTimeout),
		server.WithIdleTimeout(cfg.IdleTimeout),
	}
	if cfg.TLS.Enabled {
		tlsCfg, err := cfg.TLS.BuildServer()
		if err != nil {
			return nil, errutil.Explain(err, "hertz: build TLS")
		}
		opts = append(opts, server.WithTLS(tlsCfg))
	}
	h := server.New(opts...)
	reg(h)
	log.Debug(context.Background(), log.TagAppDef, "create hertz server success", func() []log.Field {
		return []log.Field{
			log.String("addr", cfg.Addr),
			log.Bool("tls", cfg.TLS.Enabled),
			log.String("read_timeout", cfg.ReadTimeout.String()),
			log.String("write_timeout", cfg.WriteTimeout.String()),
			log.String("idle_timeout", cfg.IdleTimeout.String()),
		}
	})
	return &Server{h: h}, nil
}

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
