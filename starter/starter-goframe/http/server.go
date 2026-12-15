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

package StarterGoFrameHTTP

import (
	"context"
	"sync"

	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/net/ghttp"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/errutil"
)

// RegisterFunc registers the application's routes and middleware on this
// server, after the starter has built the *ghttp.Server from Config and before
// it serves. It is required: a configured entry without one fails at startup
// instead of silently serving nothing.
//
// It is called once per ${spring.goframe-http.<name>} entry, and name is that
// entry's name. Which bean an entry uses is explicit config, never a naming
// convention: the entry's ${register-func} key names it, and an empty key means
// the single RegisterFunc bean in the container (an error once several are
// registered). A single bean therefore serves every instance when its function
// dispatches on the name it is handed:
//
//	gs.Provide(func() StarterGoFrameHTTP.RegisterFunc {
//		return func(name string, s *StarterGoFrameHTTP.Server) error {
//			s.HTTP().BindHandler("/", handler)
//			return nil
//		}
//	})
//
// The server is built from [Config] (address, name).
type RegisterFunc func(name string, s *Server) error

// Server adapts a goframe HTTP server to the Go-Spring server lifecycle.
type Server struct {
	svr      *ghttp.Server
	done     chan struct{}
	stopOnce sync.Once
	stopErr  error
}

// NewServer builds the *ghttp.Server from c, hands it to the application's
// [RegisterFunc], and returns the result ready to serve.
//
// An error from [RegisterFunc] is a construction error, so a failing
// registration stops startup instead of surfacing on the first request.
func NewServer(name string, c Config, r RegisterFunc) (*Server, error) {
	svr := g.Server(c.Name)
	svr.SetAddr(c.Addr)
	s := &Server{svr: svr, done: make(chan struct{})}
	if err := r(name, s); err != nil {
		return nil, errutil.Explain(err, "goframe http: register on server %q", name)
	}
	log.Debug(context.Background(), log.TagAppDef, "create goframe HTTP server success", func() []log.Field {
		return []log.Field{log.String("name", name), log.String("addr", c.Addr)}
	})
	return s, nil
}

// HTTP returns the native server, for mounting routes and middleware inside a
// [RegisterFunc].
func (s *Server) HTTP() *ghttp.Server { return s.svr }

// Run starts serving once Go-Spring signals readiness. goframe's Start() is
// non-blocking (it listens in a background goroutine), so Run blocks on done
// until Stop is called.
func (s *Server) Run(ctx context.Context, sig gs.ReadySignal) error {
	<-sig.TriggerAndWait()
	log.Info(ctx, log.TagAppDef, "goframe http server starting")
	if err := s.svr.Start(); err != nil {
		log.Error(ctx, log.TagAppDef, err, "goframe http server start failed")
		return errutil.Explain(err, "failed to start goframe http server")
	}
	<-s.done
	return nil
}

// Stop gracefully shuts down the goframe server and unblocks Run. ghttp
// Shutdown takes no context, so ctx only tags the shutdown log.
func (s *Server) Stop(ctx context.Context) error {
	s.stopOnce.Do(func() {
		log.Info(ctx, log.TagAppDef, "goframe http server shutting down")
		s.stopErr = s.svr.Shutdown()
		close(s.done)
	})
	return s.stopErr
}
