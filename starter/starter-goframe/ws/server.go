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

package StarterGoFrameWS

import (
	"context"

	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/net/ghttp"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/errutil"
)

// ServiceRegister binds routes onto the raw *ghttp.Server that Server wraps.
// It keeps Server service-agnostic: each application supplies its own route
// (typically an /echo-style route that calls r.WebSocket() to upgrade). The
// param is the raw server, not a router group, because a WebSocket upgrade
// route must not sit under goframe's response-wrapping middleware.
type ServiceRegister func(s *ghttp.Server)

// Server wraps a goframe *ghttp.Server so it satisfies gs.Server.
type Server struct {
	svr  *ghttp.Server
	done chan struct{}
}

// NewServer builds the goframe server from cfg and binds the upgrade routes
// through reg. The server is bare: no middleware, no registry — ghttp reads
// the global gsvc registry at construction, so an application that wants etcd
// registration sets it natively before this is called.
func NewServer(cfg Config, reg ServiceRegister) (*Server, error) {
	svr := g.Server(cfg.Name)
	svr.SetAddr(cfg.Addr)
	reg(svr)

	log.Debug(context.Background(), log.TagAppDef, "create goframe ws server success", func() []log.Field {
		return []log.Field{
			log.String("name", cfg.Name),
			log.String("addr", cfg.Addr),
		}
	})
	return &Server{svr: svr, done: make(chan struct{})}, nil
}

// Run starts serving once Go-Spring signals readiness. goframe's Start() is
// non-blocking, so Run blocks on done until Stop is called.
func (s *Server) Run(ctx context.Context, sig gs.ReadySignal) error {
	<-sig.TriggerAndWait()
	log.Info(ctx, log.TagAppDef, "goframe ws server starting")
	if err := s.svr.Start(); err != nil {
		log.Error(ctx, log.TagAppDef, err, "goframe ws server start failed")
		return errutil.Explain(err, "failed to start goframe ws server")
	}
	<-s.done
	return nil
}

// Stop gracefully shuts down the goframe server and unblocks Run. ghttp
// Shutdown takes no context, so ctx only tags the shutdown log.
func (s *Server) Stop(ctx context.Context) error {
	log.Info(ctx, log.TagAppDef, "goframe ws server shutting down")
	err := s.svr.Shutdown()
	close(s.done)
	return err
}
