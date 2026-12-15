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
	"sync"

	"github.com/zeromicro/go-zero/core/proc"
	"github.com/zeromicro/go-zero/core/service"
	"github.com/zeromicro/go-zero/rest"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	StarterGoZero "go-spring.org/starter-go-zero"
	"go-spring.org/stdlib/errutil"
)

// RegisterFunc registers the application's routes and middleware on the native
// server, before it serves. It is the only code seam and it is required: a
// configured server without one fails at startup instead of silently serving
// nothing.
//
//	gs.Provide(func(ctrl *Controller) StarterGoZeroREST.RegisterFunc {
//		return func(name string, s *rest.Server) error {
//			s.AddRoutes(routes(ctrl))
//			return nil
//		}
//	})
//
// name is the effective native service name (the config file's Name, the
// entry's name key, or "go-zero"). A plain function value works too, with
// nothing injected.
type RegisterFunc func(name string, s *rest.Server) error

// OptionsFunc optionally contributes native rest.RunOption values to the
// server's construction: custom 404/405 handlers, CORS, file or metrics routes
// and the like. When no OptionsFunc bean is registered, no extra options are
// passed.
//
// RestConf fields are not set here. They belong to the native config file
// ([Config.ConfigFile]); this hook exists only for what go-zero expresses as a
// construction option rather than as configuration.
type OptionsFunc func(c Config) ([]rest.RunOption, error)

// Server adapts a go-zero rest.Server to the Go-Spring server lifecycle. The
// stock go-zero pattern is a blocking svr.Start() in main(); here the server
// implements gs.Server so Go-Spring drives startup and shutdown alongside every
// other managed server.
type Server struct {
	cfg      Config
	svr      *rest.Server
	done     chan struct{}
	stopOnce sync.Once
}

var _ gs.Server = (*Server)(nil)

// NewServer builds the native server from c: the native RestConf comes from the
// config file (or go-zero's defaults), the application's [OptionsFunc] supplies
// native run options, and the application's [RegisterFunc] mounts the routes.
// A bad address, a bad config file, an error from either extension point or a
// registration failure is a construction error, so a bad configuration stops
// startup instead of surfacing on the first request.
func NewServer(c Config, shared *service.ServiceConf, opt OptionsFunc, r RegisterFunc) (*Server, error) {
	rc, err := c.RestConf()
	if err != nil {
		return nil, err
	}
	StarterGoZero.ApplyServiceConf(&rc.ServiceConf, shared)
	var opts []rest.RunOption
	if opt != nil {
		opts, err = opt(c)
		if err != nil {
			return nil, errutil.Explain(err, "go-zero rest: build server options")
		}
	}
	svr, err := rest.NewServer(rc, opts...)
	if err != nil {
		return nil, errutil.Explain(err, "go-zero rest: create server")
	}
	if err := r(rc.Name, svr); err != nil {
		return nil, errutil.Explain(err, "failed to register routes on the go-zero rest server")
	}
	log.Debug(context.Background(), log.TagAppDef, "create go-zero REST server success", func() []log.Field {
		return []log.Field{log.String("name", rc.Name), log.String("addr", c.Addr)}
	})
	return &Server{cfg: c, svr: svr, done: make(chan struct{})}, nil
}

// Run serves once Go-Spring signals readiness. rest.Server.Start blocks until
// the listener is closed, so it runs in a goroutine while Run parks on the done
// channel. go-zero binds the listener inside Start and panics on a bind
// failure; that is the native behaviour and it is left as is.
func (s *Server) Run(ctx context.Context, sig gs.ReadySignal) error {
	<-sig.TriggerAndWait()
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
	s.stopOnce.Do(func() {
		log.Info(ctx, log.TagAppDef, "go-zero rest server shutting down", log.String("addr", s.cfg.Addr))
		proc.Shutdown()
		close(s.done)
	})
	return nil
}
