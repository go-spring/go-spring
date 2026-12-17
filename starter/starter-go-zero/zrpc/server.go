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
	"sync"

	"github.com/zeromicro/go-zero/core/proc"
	"github.com/zeromicro/go-zero/core/service"
	"github.com/zeromicro/go-zero/zrpc"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	StarterGoZero "go-spring.org/starter-go-zero"
	"go-spring.org/stdlib/errutil"
	"google.golang.org/grpc"
)

// Server adapts a go-zero zrpc.RpcServer to the Go-Spring server lifecycle.
// The stock go-zero pattern is a blocking svr.Start() in main(); here the
// server implements gs.Server so Go-Spring drives startup and shutdown
// alongside every other managed server. A [Driver] builds it and returns it
// ready to serve; the standard assembly is [DefaultDriver.CreateServer].
type Server struct {
	cfg      Config
	name     string
	addr     string
	svr      *zrpc.RpcServer
	done     chan struct{}
	stopOnce sync.Once

	// regErr is written by zrpc's register callback, which runs inside Start,
	// and read by Run after regDone is closed.
	regErr  error
	regDone chan struct{}
}

// ServiceRegistrar registers the application's services on the native *grpc.Server.
// It is what a [Driver] hands [NewServer], not a container seam: zrpc runs it
// from inside its own register callback when the server starts, because the
// *grpc.Server does not exist before then. name is the effective native
// service name.
type ServiceRegistrar func(name string, s *grpc.Server) error

// NewServer builds the native server from c: the native RpcServerConf comes
// from the config file (or go-zero's defaults) with shared applied on top,
// any opts are the native gRPC server options, and register is run by zrpc
// when the server starts. It is the building block of [Driver], and what
// [DefaultDriver.CreateServer] returns (with no register and no option).
//
// A bad config file, a bad address or a bad option is a construction error.
// zrpc runs its register callback when the server starts, not when it is
// constructed, so a ServiceRegistrar error cannot fail NewServer: it is recorded
// and Run returns it as a start failure.
func NewServer(c Config, shared *service.ServiceConf, register ServiceRegistrar, opts ...grpc.ServerOption) (*Server, error) {
	conf, err := c.RpcServerConf()
	if err != nil {
		return nil, err
	}
	StarterGoZero.ApplyServiceConf(&conf.ServiceConf, shared)

	name := conf.Name
	s := &Server{
		cfg:     c,
		name:    name,
		addr:    conf.ListenOn,
		done:    make(chan struct{}),
		regDone: make(chan struct{}),
	}
	s.svr, err = zrpc.NewServer(conf, func(grpcSvr *grpc.Server) {
		defer close(s.regDone)
		if register != nil {
			s.regErr = register(name, grpcSvr)
		}
	})
	if err != nil {
		return nil, errutil.Explain(err, "go-zero zrpc: create server")
	}
	if len(opts) > 0 {
		s.svr.AddOptions(opts...)
	}
	log.Debug(context.Background(), log.TagAppDef, "create go-zero zrpc server success", func() []log.Field {
		return []log.Field{log.String("name", name), log.String("addr", conf.ListenOn)}
	})
	return s, nil
}

// Name returns the effective native service name — the config file's Name,
// the entry's name key, or "go-zero".
func (s *Server) Name() string { return s.name }

// Run serves once Go-Spring signals readiness. zrpc's Start blocks until the
// grpc server is stopped, so it runs in a goroutine while Run parks on the done
// channel. go-zero binds the listener inside Start and panics on a bind
// failure; that is the native behaviour and it is left as is.
func (s *Server) Run(ctx context.Context, sig gs.ReadySignal) error {
	<-sig.TriggerAndWait()
	log.Info(ctx, log.TagAppDef, "go-zero zrpc server starting",
		log.String("name", s.name), log.String("addr", s.addr))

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
	s.stopOnce.Do(func() {
		log.Info(ctx, log.TagAppDef, "go-zero zrpc server shutting down",
			log.String("name", s.name), log.String("addr", s.addr))
		proc.Shutdown()
		close(s.done)
	})
	return nil
}
