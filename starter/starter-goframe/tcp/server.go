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

package StarterGoFrameTCP

import (
	"context"
	"sync/atomic"

	"github.com/gogf/gf/v2/net/gtcp"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
)

// ServiceRegister binds a connection handler onto the raw *gtcp.Server that
// Server wraps (via s.SetHandler). It keeps Server protocol-agnostic: each
// application supplies its own handler.
type ServiceRegister func(s *gtcp.Server)

// Server wraps a goframe *gtcp.Server so it satisfies gs.Server. gtcp has no
// Start/Stop pair: Run owns the Accept loop and blocks, so it runs in its own
// goroutine and Stop closes the listener.
type Server struct {
	svr    *gtcp.Server
	done   chan struct{}
	runErr chan error
	// stopping is set before the listener is closed so Run can tell the
	// resulting accept error apart from a real serve failure.
	stopping atomic.Bool
}

// NewServer builds the gtcp server from cfg with a nil handler, then lets reg
// attach the connection handler via SetHandler. The server is bare: no
// registration, no discovery — gtcp does not integrate with gsvc.
func NewServer(cfg Config, reg ServiceRegister) (*Server, error) {
	s := gtcp.NewServer(cfg.Addr, nil, cfg.Name)
	reg(s)

	log.Debug(context.Background(), log.TagAppDef, "create goframe tcp server success", func() []log.Field {
		return []log.Field{
			log.String("name", cfg.Name),
			log.String("addr", cfg.Addr),
		}
	})
	return &Server{
		svr:    s,
		done:   make(chan struct{}),
		runErr: make(chan error, 1),
	}, nil
}

// Run starts serving once Go-Spring signals readiness and parks until Stop
// closes done. gtcp.Server.Run() is blocking (it owns the Accept loop), so it
// runs in its own goroutine and forwards any error out through runErr; a
// late bind failure therefore surfaces as a Run error. After Stop the Accept
// error caused by Close lands in the buffered channel and is dropped.
func (s *Server) Run(ctx context.Context, sig gs.ReadySignal) error {
	<-sig.TriggerAndWait()
	log.Info(ctx, log.TagAppDef, "goframe tcp server starting")
	go func() { s.runErr <- s.svr.Run() }()
	select {
	case <-s.done:
		return nil
	case err := <-s.runErr:
		if s.stopping.Load() {
			// The accept loop ended because Stop closed the listener.
			<-s.done
			return nil
		}
		return err
	}
}

// Stop closes the gtcp listener and unblocks Run. gtcp Close takes no
// context, so ctx only tags the shutdown log.
func (s *Server) Stop(ctx context.Context) error {
	log.Info(ctx, log.TagAppDef, "goframe tcp server shutting down")
	s.stopping.Store(true)
	err := s.svr.Close()
	close(s.done)
	return err
}
