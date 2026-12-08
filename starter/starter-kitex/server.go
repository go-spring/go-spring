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

package StarterKitex

import (
	"context"
	"net"

	"github.com/cloudwego/kitex/pkg/rpcinfo"
	"github.com/cloudwego/kitex/server"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/errutil"
)

// ServiceRegister binds a service handler onto the native Kitex
// server.Server, typically wrapping a generated xxxservice.RegisterService.
type ServiceRegister func(svr server.Server) error

// Server adapts a Kitex server.Server to the Go-Spring server lifecycle.
type Server struct {
	addr string
	name string
	reg  ServiceRegister
	svr  server.Server
	done chan struct{}
}

// NewServer builds the native server.Server from cfg, applies reg and appends
// opts after the options derived from cfg, so the application's native
// options win. The server carries no middleware, registry or observability:
// pass server.WithSuite / server.WithRegistry / server.WithRegistryInfo in
// opts when the application means them. It returns an error when Addr cannot
// be resolved or reg fails, so the server fails at construction instead of on
// the first call.
func NewServer(cfg Config, reg ServiceRegister, opts ...server.Option) (*Server, error) {
	addr, err := net.ResolveTCPAddr("tcp", cfg.Addr)
	if err != nil {
		return nil, errutil.Explain(err, "kitex: resolve addr %s", cfg.Addr)
	}
	opts = append([]server.Option{
		server.WithServiceAddr(addr),
		server.WithServerBasicInfo(&rpcinfo.EndpointBasicInfo{
			ServiceName: cfg.Name,
		}),
	}, opts...)
	if cfg.CompatibleUnaryMiddleware {
		opts = append(opts, server.WithCompatibleMiddlewareForUnary())
	}
	svr := server.NewServer(opts...)
	if err = reg(svr); err != nil {
		return nil, errutil.Explain(err, "kitex: register service")
	}
	log.Debug(context.Background(), log.TagAppDef, "create kitex server success", func() []log.Field {
		return []log.Field{
			log.String("addr", cfg.Addr), log.String("service", cfg.Name),
			log.Bool("compatible_unary_middleware", cfg.CompatibleUnaryMiddleware),
		}
	})
	return &Server{addr: cfg.Addr, name: cfg.Name, reg: reg, svr: svr, done: make(chan struct{})}, nil
}

var _ gs.Server = (*Server)(nil)

// Run serves after Go-Spring signals readiness and blocks until the server
// exits or Stop is called. Kitex binds the listener inside Run, so a port
// conflict surfaces here rather than at construction.
func (s *Server) Run(ctx context.Context, sig gs.ReadySignal) error {
	<-sig.TriggerAndWait()
	// The listening address rides on the context: every line this server logs
	// about its own lifecycle carries it without repeating it.
	ctx = log.WithFields(ctx, log.String("addr", s.addr))
	log.Info(ctx, log.TagAppDef, "kitex server starting", log.String("service", s.name))
	errCh := make(chan error, 1)
	go func() { errCh <- s.svr.Run() }()
	select {
	case err := <-errCh:
		if err != nil {
			log.Error(ctx, log.TagAppDef, err, "kitex server failed")
			return errutil.Explain(err, "failed to serve on %s", s.addr)
		}
		log.Debug(ctx, log.TagAppDef, "kitex server stopped", nil)
		return nil
	case <-s.done:
		return nil
	}
}

// Stop stops the Kitex server. Kitex's Stop is a one-shot that only acts on a
// server whose Run has already bound its listener, so Stop must be called
// after Run has started serving, which is the Go-Spring lifecycle order.
func (s *Server) Stop(ctx context.Context) error {
	log.Info(ctx, log.TagAppDef, "kitex server shutting down", log.String("addr", s.addr))
	err := s.svr.Stop()
	close(s.done)
	return err
}
