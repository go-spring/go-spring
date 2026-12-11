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

// Server adapts a goframe TCP server to the Go-Spring server lifecycle.
type Server struct {
	svr      *gtcp.Server
	done     chan struct{}
	runErr   chan error
	stopping atomic.Bool
}

// NewServer wraps an assembled *gtcp.Server in a [Server]. It is how a
// Driver returns what it built.
func NewServer(svr *gtcp.Server) *Server {
	return &Server{svr: svr, done: make(chan struct{}), runErr: make(chan error, 1)}
}

// TCP returns the native server, for a Driver that binds its handler on the
// standard assembly.
func (s *Server) TCP() *gtcp.Server { return s.svr }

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
