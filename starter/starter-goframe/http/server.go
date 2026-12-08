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

	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/net/ghttp"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/errutil"
)

// ServiceRegister binds business routes onto the response-wrapping router group
// that Server sets up. It keeps Server service-agnostic: the adapter owns the
// server and goframe's routing convention, while the application supplies its
// controllers. The param is the *ghttp.RouterGroup on purpose: goframe's own
// convention is that handlers return a value which MiddlewareHandlerResponse
// wraps into the standard envelope.
type ServiceRegister func(group *ghttp.RouterGroup)

// Server wraps a goframe *ghttp.Server so it satisfies gs.Server. The stock
// goframe pattern is a blocking s.Run() in main(); here Go-Spring drives
// startup and graceful shutdown.
type Server struct {
	svr  *ghttp.Server
	done chan struct{}
}

// NewServer builds the goframe server from cfg and binds business routes
// through reg inside goframe's response-wrapping group. The server is bare:
// no metrics endpoint, no middleware beyond goframe's own response wrapper,
// no registry — ghttp reads the global gsvc registry at construction, so an
// application that wants etcd registration sets it natively before this is
// called.
func NewServer(cfg Config, reg ServiceRegister) (*Server, error) {
	svr := g.Server(cfg.Name)
	svr.SetAddr(cfg.Addr)
	svr.Group("/", func(group *ghttp.RouterGroup) {
		group.Middleware(ghttp.MiddlewareHandlerResponse)
		reg(group)
	})

	log.Debug(context.Background(), log.TagAppDef, "create goframe http server success", func() []log.Field {
		return []log.Field{
			log.String("name", cfg.Name),
			log.String("addr", cfg.Addr),
		}
	})
	return &Server{svr: svr, done: make(chan struct{})}, nil
}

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
	log.Info(ctx, log.TagAppDef, "goframe http server shutting down")
	err := s.svr.Shutdown()
	close(s.done)
	return err
}
