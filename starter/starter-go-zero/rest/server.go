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
 */package StarterGoZeroREST

import (
	"context"

	"github.com/zeromicro/go-zero/core/proc"
	"github.com/zeromicro/go-zero/core/service"
	"github.com/zeromicro/go-zero/rest"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
)

// HandlerRegister mounts routes and middleware onto the *rest.Server the
// server is about to serve. It receives the server exactly as go-zero built
// it, so the application owns the whole chain.
type HandlerRegister func(svr *rest.Server)

// Server adapts a go-zero rest.Server to the Go-Spring server lifecycle. The
// stock go-zero pattern is a blocking svr.Start() in main(); here the server
// implements gs.Server so Go-Spring drives startup and shutdown alongside
// every other managed server.
type Server struct {
	cfg  Config
	svr  *rest.Server
	done chan struct{}
}

// NewServer builds a rest.Server from cfg, applies the configure functions to
// the RestConf (tuning the application means: timeouts, CORS, middlewares,
// TLS...) and then hands the server to reg. It returns an error when Addr is
// not host:port, so the server fails at construction instead of on start.
func NewServer(cfg Config, reg HandlerRegister, configure ...func(*rest.RestConf)) (*Server, error) {
	host, port, err := cfg.hostPort()
	if err != nil {
		return nil, err
	}
	rc := rest.RestConf{
		ServiceConf: service.ServiceConf{Name: cfg.Name},
		Host:        host,
		Port:        port,
	}
	for _, f := range configure {
		f(&rc)
	}
	svr := rest.MustNewServer(rc)
	reg(svr)
	log.Debug(context.Background(), log.TagAppDef, "create go-zero rest server success", func() []log.Field {
		return []log.Field{log.String("addr", cfg.Addr), log.String("service", cfg.Name)}
	})
	return &Server{cfg: cfg, svr: svr, done: make(chan struct{})}, nil
}

var _ gs.Server = (*Server)(nil)

// Run serves once Go-Spring signals readiness. rest.Server.Start blocks
// until the listener is closed, so it runs in a goroutine while Run parks on
// the done channel. go-zero binds the listener inside Start and panics on a
// bind failure; that is the native behaviour and it is left as is.
func (s *Server) Run(ctx context.Context, sig gs.ReadySignal) error {
	<-sig.TriggerAndWait()
	// The listening address rides on the context: every line this server logs
	// about its own lifecycle carries it without repeating it.
	ctx = log.WithFields(ctx, log.String("addr", s.cfg.Addr))
	log.Info(ctx, log.TagAppDef, "go-zero rest server starting", log.String("service", s.cfg.Name))
	errCh := make(chan struct{})
	go func() {
		s.svr.Start()
		close(errCh)
	}()
	select {
	case <-errCh:
		log.Debug(ctx, log.TagAppDef, "go-zero rest server stopped", nil)
		return nil
	case <-s.done:
		return nil
	}
}

// Stop closes the listener and drains in-flight requests. go-zero does not
// expose a per-server stop: the listener is closed by the process-wide
// shutdown phase (proc.Shutdown, the same listeners go-zero's own signal
// handler runs), so Stop runs it. The native rest.Server.Stop only closes the
// logx writer and is deliberately not called. ctx only tags the shutdown log,
// because that phase takes no context.
func (s *Server) Stop(ctx context.Context) error {
	log.Info(ctx, log.TagAppDef, "go-zero rest server shutting down", log.String("addr", s.cfg.Addr))
	proc.Shutdown()
	close(s.done)
	return nil
}
