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

package StarterGoFrameGRPC

import (
	"context"

	"github.com/gogf/gf/contrib/rpc/grpcx/v2"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	"google.golang.org/grpc"
)

// serverTag tags this starter's server logs.
var serverTag = log.RegisterAppTag("goframe_grpc", "server")

// Server is the bean that assembles a goframe gRPC [Instance]. Every entry
// spring.goframe-grpc.<name> requires exactly one Server bean, named <name>;
// [NewInstance] is the standard assembly an application's Server bean builds
// on.
//
// The name a Server receives is OPAQUE: it identifies the entry and is
// good for logs and labels only. A server with different services is another
// Server bean, named after its own entry.
type Server interface {
	Build(ctx context.Context, name string, config Config, runtime *inbound.Runtime) (*Instance, error)
}

// Instance is what a goframe gRPC server serves with: the native registrar
// the application registers its services on, the address it listens on and
// the grpcx server the lifecycle runs.
type Instance struct {
	GRPC grpc.ServiceRegistrar
	Addr string
	svr  *grpcx.GrpcServer
}

// NewInstance builds the standard [Instance]: a *grpcx.GrpcServer from
// config, with any opts appended after the ones [Config.GrpcServerConfig]
// derives, and no service registered. A Server bean calls it, registers its
// services on [Instance.GRPC] and adds what else the application owns.
func NewInstance(config Config, opts ...grpc.ServerOption) (*Instance, error) {
	cfg := config.GrpcServerConfig()
	cfg.Options = append(cfg.Options, opts...)
	svr := grpcx.Server.New(cfg)
	return &Instance{GRPC: svr.Server, Addr: config.Addr, svr: svr}, nil
}

// ServerStarter adapts a goframe gRPC [Instance] to the Go-Spring server
// lifecycle.
type ServerStarter struct {
	name     string
	instance *Instance
	done     chan struct{}
}

// NewServerStarter wraps a goframe gRPC [Instance] for the Go-Spring
// lifecycle.
func NewServerStarter(name string, instance *Instance) *ServerStarter {
	return &ServerStarter{name: name, instance: instance, done: make(chan struct{})}
}

var _ gs.Server = (*ServerStarter)(nil)

// Run starts serving once Go-Spring signals readiness. grpcx.Server.Start is
// non-blocking (it binds the listener and spawns Serve in a goroutine), so Run
// blocks on done until Stop is called. Run has no error path: grpcx reports
// bind and registration failures through its logger, which exits the process.
//
// Note: grpcx.Start serves through grpcx.Run, which also installs grpcx's own
// gproc shutdown handler. That handler stops the native server directly, beside
// this starter's Stop; GracefulStop is safe to call more than once, so whichever
// fires first tears it down and the other is a no-op.
func (s *ServerStarter) Run(ctx context.Context, sig gs.ReadySignal) error {
	<-sig.TriggerAndWait()
	log.Info(ctx, serverTag, "goframe grpc server starting",
		log.String("name", s.name), log.String("addr", s.instance.Addr))
	s.instance.svr.Start()
	<-s.done
	return nil
}

// Stop gracefully stops the underlying grpcx server (grpc.Server.GracefulStop)
// and unblocks Run. grpcx Stop takes no context, so ctx only tags the
// shutdown log.
func (s *ServerStarter) Stop(ctx context.Context) error {
	log.Info(ctx, serverTag, "goframe grpc server shutting down",
		log.String("name", s.name), log.String("addr", s.instance.Addr))
	s.instance.svr.Stop()
	close(s.done)
	return nil
}
