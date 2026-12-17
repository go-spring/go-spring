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

// Server adapts a goframe HTTP server to the Go-Spring server lifecycle. A [Driver] builds it and returns
// it ready to serve; the standard assembly is [DefaultDriver.CreateServer].
type Server struct {
	svr      *ghttp.Server
	done     chan struct{}
	stopOnce sync.Once
	stopErr  error
}

// NewServer builds the *ghttp.Server from c and returns it wrapped for the
// Go-Spring lifecycle, nothing mounted — the building block of [Driver], and
// what [DefaultDriver.CreateServer] returns. A driver mounts its routes and
// middleware on [Server.HTTP]; one that wants a differently configured native.
func NewServer(name string, c Config) (*Server, error) {
	svr := g.Server(c.Name)
	svr.SetAddr(c.Addr)
	log.Debug(context.Background(), log.TagAppDef, "create goframe HTTP server success", func() []log.Field {
		return []log.Field{log.String("name", name), log.String("addr", c.Addr)}
	})
	return &Server{svr: svr, done: make(chan struct{})}, nil
}

// HTTP returns the native server, for mounting routes and middleware inside a
// [Driver].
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
