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

package StarterDubbo

import (
	"context"

	"dubbo.apache.org/dubbo-go/v3/server"
	// The imports package registers dubbo-go's protocol/registry plugins; the
	// library owns it so the configured protocol works without the application
	// knowing about it. The application's registry choice still needs the
	// matching plugin, which comes with the option it passes.
	_ "dubbo.apache.org/dubbo-go/v3/imports"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/errutil"
)

// Server adapts a dubbo-go server to the Go-Spring server lifecycle.
type Server struct {
	addr string
	svr  *server.Server
	done chan struct{}
}

// NewServer wraps an assembled dubbo-go *server.Server in a [Server]. It is
// how a Driver returns what it built.
func NewServer(cfg Config, svr *server.Server) *Server {
	return &Server{addr: cfg.Addr, svr: svr, done: make(chan struct{})}
}

// Dubbo returns the native server, for a Driver that registers its services
// on the standard assembly.
func (s *Server) Dubbo() *server.Server { return s.svr }

// Run serves after Go-Spring signals readiness and blocks until Serve fails or
// Stop is called. dubbo-go's Serve never returns on its own, so an error here
// means the export or the listener failed.
func (s *Server) Run(ctx context.Context, sig gs.ReadySignal) error {
	<-sig.TriggerAndWait()
	ctx = log.WithFields(ctx, log.String("addr", s.addr))
	log.Info(ctx, log.TagAppDef, "dubbo server starting", log.String("addr", s.addr))
	errCh := make(chan error, 1)
	go func() {
		errCh <- s.svr.Serve()
	}()
	select {
	case err := <-errCh:
		log.Error(ctx, log.TagAppDef, err, "dubbo server failed")
		return errutil.Explain(err, "failed to serve dubbo server")
	case <-s.done:
		log.Debug(ctx, log.TagAppDef, "dubbo server stopped", nil)
		return nil
	}
}

// Stop signals Run to return so Go-Spring can complete its shutdown sequence.
// dubbo-go's *server.Server exposes no Stop: Serve blocks on an unbounded
// select, and graceful shutdown in dubbo-go is driven by its own OS signal
// handler, not by a method. The listener is therefore released when the
// process exits, and in-flight requests are bounded by that handler's
// configuration. ctx is only used for logging.
func (s *Server) Stop(ctx context.Context) error {
	log.Info(ctx, log.TagAppDef, "dubbo server shutting down", log.String("addr", s.addr))
	close(s.done)
	return nil
}
