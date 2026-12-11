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
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/errutil"
)

// Server adapts a Hertz engine to the Go-Spring server lifecycle. The engine
// owns its listener and serves either plaintext HTTP or, when built with TLS,
// HTTPS.
type Server struct {
	h *server.Hertz
}

// NewServer wraps an assembled engine in a [Server]. It is how a Driver that
// REPLACES the standard assembly returns what it built.
func NewServer(h *server.Hertz) *Server {
	return &Server{h: h}
}

// Hertz returns the native engine, for a Driver that mounts routes and
// middleware on the standard assembly.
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
