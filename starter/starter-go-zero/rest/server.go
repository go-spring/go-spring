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

package StarterGoZeroREST

import (
	"context"

	"github.com/zeromicro/go-zero/core/proc"
	"github.com/zeromicro/go-zero/rest"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/errutil"
)

// RegisterFunc registers the application's routes and middleware on the native
// server, before it serves. It is the server bean's switch: without a
// RegisterFunc bean the starter creates no server at all.
//
//	gs.Provide(func(ctrl *Controller) StarterGoZeroREST.RegisterFunc {
//		return func(s *rest.Server) error {
//			s.AddRoutes(routes(ctrl))
//			return nil
//		}
//	})
//
// A plain function value works too, with nothing injected. There is one per
// process, like the server.
type RegisterFunc func(s *rest.Server) error

// OptionsFunc contributes native rest.RestConf fields before the server is
// built: TLS, timeouts, CORS, middlewares and the go-zero tracing/metrics
// agents. The starter registers a no-op default; an application bean of this
// type replaces it.
type OptionsFunc func(c Config, conf *rest.RestConf) error

// Server adapts a go-zero rest.Server to the Go-Spring server lifecycle. The
// stock go-zero pattern is a blocking svr.Start() in main(); here the server
// implements gs.Server so Go-Spring drives startup and shutdown alongside
// every other managed server.
type Server struct {
	cfg  Config
	svr  *rest.Server
	done chan struct{}
}

// NewServer builds the native server from c: the bound config is mapped onto a
// rest.RestConf, the application's [OptionsFunc] tunes it, and the native
// server is handed to the application's [RegisterFunc]. A bad address, an
// error from either extension point, or a registration failure is a
// construction error.
func NewServer(c Config, opt OptionsFunc, r RegisterFunc) (*Server, error) {
	conf, err := c.RestConf()
	if err != nil {
		return nil, err
	}
	if err := opt(c, &conf); err != nil {
		return nil, errutil.Explain(err, "go-zero rest: apply options")
	}
	svr := rest.MustNewServer(conf)
	if err := r(svr); err != nil {
		return nil, errutil.Explain(err, "failed to register routes on the go-zero rest server")
	}
	log.Debug(context.Background(), log.TagAppDef, "create go-zero REST server success", func() []log.Field {
		return []log.Field{log.String("name", c.Name), log.String("addr", c.Addr)}
	})
	return &Server{cfg: c, svr: svr, done: make(chan struct{})}, nil
}

// Run serves once Go-Spring signals readiness. rest.Server.Start blocks
// until the listener is closed, so it runs in a goroutine while Run parks on
// the done channel. go-zero binds the listener inside Start and panics on a
// bind failure; that is the native behaviour and it is left as is.
func (s *Server) Run(ctx context.Context, sig gs.ReadySignal) error {
	<-sig.TriggerAndWait()
	// The listening address rides on the context: every line this server logs
	// about its own lifecycle carries it without repeating it.
	ctx = log.WithFields(ctx, log.String("addr", s.cfg.Addr))
	log.Info(ctx, log.TagAppDef, "go-zero rest server starting", log.String("addr", s.cfg.Addr))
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
