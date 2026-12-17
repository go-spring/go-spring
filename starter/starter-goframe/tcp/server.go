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
	"sync"
	"sync/atomic"

	"github.com/gogf/gf/v2/net/gtcp"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
)

// Server adapts a goframe TCP server to the Go-Spring server lifecycle. A [Driver] builds it and returns
// it ready to serve; the standard assembly is [DefaultDriver.CreateServer].
type Server struct {
	svr      *gtcp.Server
	done     chan struct{}
	runErr   chan error
	stopping atomic.Bool
	stopOnce sync.Once
	stopErr  error
}

// NewServer builds the *gtcp.Server from c and returns it wrapped for the
// Go-Spring lifecycle, no handler bound — the building block of [Driver], and
// what [DefaultDriver.CreateServer] returns. A driver binds its handler on
// [Server.TCP].
func NewServer(name string, c Config) (*Server, error) {
	log.Debug(context.Background(), log.TagAppDef, "create goframe TCP server success", func() []log.Field {
		return []log.Field{log.String("name", name), log.String("addr", c.Addr)}
	})
	return &Server{
		svr:    gtcp.NewServer(c.Addr, nil, c.Name),
		done:   make(chan struct{}),
		runErr: make(chan error, 1),
	}, nil
}

// TCP returns the native server, for binding a handler inside a
// [Driver].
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
	s.stopOnce.Do(func() {
		log.Info(ctx, log.TagAppDef, "goframe tcp server shutting down")
		s.stopping.Store(true)
		s.stopErr = s.svr.Close()
		close(s.done)
	})
	return s.stopErr
}
