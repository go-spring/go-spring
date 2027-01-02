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
	"github.com/zeromicro/go-zero/core/service"
	"github.com/zeromicro/go-zero/zrpc"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	StarterGoZero "go-spring.org/starter-go-zero"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/goutil"
	"google.golang.org/grpc"
)

// serverTag tags this starter's server logs.
var serverTag = log.RegisterAppTag("gozero_zrpc", "server")

// Server is the bean that assembles a go-zero zRPC [Instance]. The process
// requires exactly one Server bean, named "go-zero-zrpc"; [NewInstance] is the
// standard assembly an application's Server bean builds on.
//
// The name a Server receives is OPAQUE: it identifies the family and is good
// for logs and labels only. Per-process differences belong in [Config] and in
// the config file it names.
type Server interface {
	Build(ctx context.Context, name string, config Config, runtime *inbound.Runtime) (*Instance, error)
}

// Instance is what a go-zero zRPC server serves with: the native server, its
// effective service name and its listen address.
type Instance struct {
	RPC  *zrpc.RpcServer
	Name string
	Addr string

	// regErr is written by zrpc's register callback, which runs inside Start,
	// and read by ServerStarter.Run after regDone is closed.
	regErr  error
	regDone chan struct{}
}

// ServiceRegistrar registers the application's services on the native *grpc.Server.
// It is what a [Server] bean hands [NewInstance], not a container seam: zrpc
// runs it from inside its own register callback when the server starts,
// because the *grpc.Server does not exist before then. name is the effective
// native service name.
type ServiceRegistrar func(name string, s *grpc.Server) error

// NewInstance builds the standard [Instance]: the native RpcServerConf comes
// from the config file (or go-zero's defaults) with shared applied on top, the
// tls block becomes the server's grpc.Creds option, any opts are the native
// gRPC server options after it, and register is run by zrpc when the server
// starts. It registers no service of the application's; a Server bean calls
// it and hands it the registrar.
//
// A bad config file, a bad address, a bad tls block or a bad option is a
// construction error.
// zrpc runs its register callback when the server starts, not when it is
// constructed, so a ServiceRegistrar error cannot fail NewInstance: it is
// recorded and Run returns it as a start failure.
func NewInstance(c Config, shared *service.ServiceConf, register ServiceRegistrar, opts ...grpc.ServerOption) (*Instance, error) {
	conf, err := c.RpcServerConf()
	if err != nil {
		return nil, err
	}
	StarterGoZero.ApplyServiceConf(&conf.ServiceConf, shared)

	name := conf.Name
	s := &Instance{
		Name:    name,
		Addr:    conf.ListenOn,
		regDone: make(chan struct{}),
	}
	tlsOpt, err := c.tlsServerOption()
	if err != nil {
		return nil, err
	}
	s.RPC, err = zrpc.NewServer(conf, func(grpcSvr *grpc.Server) {
		defer close(s.regDone)
		if register != nil {
			s.regErr = register(name, grpcSvr)
		}
	})
	if err != nil {
		return nil, errutil.Explain(err, "go-zero zrpc: create server")
	}
	if tlsOpt != nil {
		s.RPC.AddOptions(tlsOpt)
	}
	s.RPC.AddOptions(opts...)
	return s, nil
}

// ServerStarter adapts a go-zero zRPC [Instance] to the Go-Spring server
// lifecycle. The stock go-zero pattern is a blocking svr.Start() in main();
// here the starter implements gs.Server so Go-Spring drives startup and
// shutdown alongside every other managed server.
type ServerStarter struct {
	name     string
	instance *Instance
	done     chan struct{}
}

var _ gs.Server = (*ServerStarter)(nil)

// NewServerStarter wraps a go-zero zRPC [Instance] for the Go-Spring lifecycle.
func NewServerStarter(name string, instance *Instance) *ServerStarter {
	return &ServerStarter{name: name, instance: instance, done: make(chan struct{})}
}

// Run serves once Go-Spring signals readiness. zrpc's Start blocks until the
// grpc server is stopped, so it runs in a goroutine while Run parks until Start
// returns, fails, or Stop is called. go-zero binds the listener inside Start,
// so the address is not probed at construction: one it cannot listen on panics
// out of Start, which the goroutine turns into a Run error through
// goutil.SafeRun instead of letting the panic kill the process.
//
// zrpc runs the [ServiceRegistrar] inside Start, before serving, so its error
// cannot fail construction; Run returns it as a start failure.
func (s *ServerStarter) Run(ctx context.Context, sig gs.ReadySignal) error {
	<-sig.TriggerAndWait()
	log.Info(ctx, serverTag, "go-zero zrpc server starting",
		log.String("name", s.instance.Name), log.String("addr", s.instance.Addr))

	errCh := make(chan error, 1)
	goutil.Go(ctx, func(ctx context.Context) {
		errCh <- goutil.SafeRun(ctx, func(context.Context) error {
			s.instance.RPC.Start()
			return nil
		})
	}, goutil.InheritCancel)
	regDone := s.instance.regDone
	for {
		select {
		case <-regDone:
			// Registration runs inside Start, before Serve. Disable this case
			// and report the error, if any, as a start failure.
			regDone = nil
			if err := s.instance.regErr; err != nil {
				return errutil.Explain(err, "go-zero zrpc: register services on server %q", s.name)
			}
		case err := <-errCh:
			if err != nil {
				log.Error(ctx, serverTag, err, "go-zero zrpc server failed",
					log.String("name", s.name), log.String("addr", s.instance.Addr))
				return errutil.Explain(err, "go-zero zrpc: serve server %q", s.name)
			}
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
func (s *ServerStarter) Stop(ctx context.Context) error {
	log.Info(ctx, serverTag, "go-zero zrpc server shutting down",
		log.String("name", s.instance.Name), log.String("addr", s.instance.Addr))
	proc.Shutdown()
	close(s.done)
	return nil
}
