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

package StarterGoZeroZRPC

import (
	"context"

	"github.com/zeromicro/go-zero/core/proc"
	"github.com/zeromicro/go-zero/zrpc"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/errutil"
	"google.golang.org/grpc"
)

// RegisterFunc registers the application's services on the native gRPC server,
// before it serves. It is the server bean's switch: without a RegisterFunc bean
// the starter creates no server at all.
//
//	gs.Provide(func(provider *GreetProvider) StarterGoZeroZRPC.RegisterFunc {
//		return func(s *grpc.Server) error {
//			greet.RegisterGreetServer(s, provider)
//			return nil
//		}
//	})
//
// A plain function value works too, with nothing injected. There is one per
// process, like the server.
type RegisterFunc func(s *grpc.Server) error

// OptionsFunc contributes native zrpc.RpcServerConf fields before the server is
// built and, when needed, native grpc.ServerOption values: TLS, the etcd
// registry, timeouts, auth, middlewares and the go-zero tracing/metrics
// agents. The starter registers a no-op default; an application bean of this
// type replaces it.
type OptionsFunc func(c Config, conf *zrpc.RpcServerConf) ([]grpc.ServerOption, error)

// Server adapts a go-zero zrpc.RpcServer to the Go-Spring server lifecycle.
// The stock go-zero pattern is a blocking svr.Start() in main(); here the
// server implements gs.Server so Go-Spring drives startup and shutdown
// alongside every other managed server.
type Server struct {
	cfg  Config
	svr  *zrpc.RpcServer
	done chan struct{}

	// regErr is written by zrpc's register callback, which runs inside Start,
	// and read by Run after regDone is closed.
	regErr  error
	regDone chan struct{}
}

// NewServer builds the native server from c: the bound config is mapped onto a
// zrpc.RpcServerConf, the application's [OptionsFunc] tunes it, zrpc constructs
// the server and the application's [RegisterFunc] registers services from
// inside zrpc's register callback. A bad address or an error from the
// OptionsFunc is a construction error.
//
// zrpc runs its register callback when the server starts, not when it is
// constructed (the *grpc.Server does not exist before then). A RegisterFunc
// error therefore cannot fail NewServer: the callback stops the native server
// and Run returns the error. See the package README.
func NewServer(c Config, opt OptionsFunc, r RegisterFunc) (*Server, error) {
	conf := c.RpcServerConf()
	opts, err := opt(c, &conf)
	if err != nil {
		return nil, errutil.Explain(err, "go-zero zrpc: apply options")
	}

	s := &Server{cfg: c, done: make(chan struct{}), regDone: make(chan struct{})}
	s.svr = zrpc.MustNewServer(conf, func(gs *grpc.Server) {
		defer close(s.regDone)
		s.regErr = r(gs)
	})
	if len(opts) > 0 {
		s.svr.AddOptions(opts...)
	}
	log.Debug(context.Background(), log.TagAppDef, "create go-zero zrpc server success", func() []log.Field {
		return []log.Field{log.String("name", c.Name), log.String("addr", c.Addr)}
	})
	return s, nil
}

// Run serves once Go-Spring signals readiness. zrpc's Start blocks until the
// grpc server is stopped, so it runs in a goroutine while Run parks on the
// done channel. go-zero binds the listener inside Start and panics on a bind
// failure; that is the native behaviour and it is left as is.
func (s *Server) Run(ctx context.Context, sig gs.ReadySignal) error {
	<-sig.TriggerAndWait()
	// The listening address rides on the context: every line this server logs
	// about its own lifecycle carries it without repeating it.
	ctx = log.WithFields(ctx, log.String("addr", s.cfg.Addr))
	log.Info(ctx, log.TagAppDef, "go-zero zrpc server starting", log.String("addr", s.cfg.Addr))
	errCh := make(chan struct{})
	go func() {
		s.svr.Start()
		close(errCh)
	}()
	regDone := s.regDone
	for {
		select {
		case <-regDone:
			// Registration runs inside Start, before Serve. Disable this case
			// and report the error, if any, as a start failure.
			regDone = nil
			if s.regErr != nil {
				return errutil.Explain(s.regErr, "failed to register services on the go-zero zrpc server")
			}
		case <-errCh:
			log.Debug(ctx, log.TagAppDef, "go-zero zrpc server stopped", nil)
			return nil
		case <-s.done:
			return nil
		}
	}
}

// Stop gracefully stops the grpc server. go-zero does not expose a per-server
// stop: the server is closed by the process-wide shutdown phase (proc.Shutdown,
// the same listeners go-zero's own signal handler runs), so Stop runs it. The
// native zrpc.RpcServer.Stop only closes the logx writer and is deliberately
// not called. ctx only tags the shutdown log, because that phase takes no
// context.
func (s *Server) Stop(ctx context.Context) error {
	log.Info(ctx, log.TagAppDef, "go-zero zrpc server shutting down", log.String("addr", s.cfg.Addr))
	proc.Shutdown()
	close(s.done)
	return nil
}
