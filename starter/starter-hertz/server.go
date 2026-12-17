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
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/errutil"
)

// serverTag tags this starter's own lifecycle logs, so they can be routed and
// filtered apart from the application's events.
var serverTag = log.RegisterAppTag("hertz", "server")

// Server adapts a Hertz engine to the Go-Spring server lifecycle. The engine
// owns its listener and serves either plaintext HTTP or, when built with TLS,
// HTTPS. A [Driver] builds it and returns it ready to serve; the standard
// assembly is [DefaultDriver.CreateServer].
type Server struct {
	name string
	addr string
	h    *server.Hertz
	// stopped is set by Stop. The engine reports its own listener being closed
	// by Shutdown as an accept error out of Run; the flag tells Run that this
	// is the normal end of a server rather than a failure.
	stopped atomic.Bool
}

// NewServer wraps an engine in the Go-Spring server lifecycle — the building
// block of the REPLACE shape of [Driver], and what [DefaultDriver.CreateServer]
// uses once the standard assembly is built. A driver that builds its own
// server.Hertz (its own config.Options, a wrapped transport) calls it with
// what it built; Run serves h and Stop shuts it down. addr is what Run logs.
func NewServer(name, addr string, h *server.Hertz) *Server {
	return &Server{name: name, addr: addr, h: h}
}

// Hertz returns the native engine, for mounting routes, middleware and
// per-engine tuning inside a [Driver].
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
