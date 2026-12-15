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
	"go-spring.org/stdlib/errutil"
)

// RegisterFunc binds the application's handler on this server, after the
// starter has built the *gtcp.Server from Config and before it serves. It is
// required: a configured entry without one fails at startup instead of
// silently serving nothing.
//
// It is called once per ${spring.goframe-tcp.<name>} entry, and name is that
// entry's name. Which bean an entry uses is explicit config, never a naming
// convention: the entry's ${register-func} key names it, and an empty key means
// the single RegisterFunc bean in the container (an error once several are
// registered). A single bean therefore serves every instance when its function
// dispatches on the name it is handed:
//
//	gs.Provide(func() StarterGoFrameTCP.RegisterFunc {
//		return func(name string, s *StarterGoFrameTCP.Server) error {
//			s.TCP().SetHandler(func(conn *gtcp.Conn) { ... })
//			return nil
//		}
//	})
//
// The server is built from [Config] (address, name).
type RegisterFunc func(name string, s *Server) error

// Server adapts a goframe TCP server to the Go-Spring server lifecycle.
type Server struct {
	svr      *gtcp.Server
	done     chan struct{}
	runErr   chan error
	stopping atomic.Bool
	stopOnce sync.Once
	stopErr  error
}

// NewServer builds the *gtcp.Server from c, hands it to the application's
// [RegisterFunc], and returns the result ready to serve.
//
// An error from [RegisterFunc] is a construction error, so a failing
// registration stops startup instead of surfacing on the first connection.
func NewServer(name string, c Config, r RegisterFunc) (*Server, error) {
	s := &Server{
		svr:    gtcp.NewServer(c.Addr, nil, c.Name),
		done:   make(chan struct{}),
		runErr: make(chan error, 1),
	}
	if err := r(name, s); err != nil {
		return nil, errutil.Explain(err, "goframe tcp: register on server %q", name)
	}
	log.Debug(context.Background(), log.TagAppDef, "create goframe TCP server success", func() []log.Field {
		return []log.Field{log.String("name", name), log.String("addr", c.Addr)}
	})
	return s, nil
}

// TCP returns the native server, for binding a handler inside a
// [RegisterFunc].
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
