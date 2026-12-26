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

package StarterGRPCServer

import (
	"context"
	"net"

	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/errutil"
	"google.golang.org/grpc"
)

// serverTag tags this starter's server logs.
var serverTag = log.RegisterAppTag("grpc", "server")

// Server is the bean that assembles a gRPC [Instance]. Every entry
// spring.grpc.<name> requires exactly one Server bean, named <name>;
// [NewInstance] is the standard assembly an application's Server bean builds
// on.
//
// The name a Server receives is OPAQUE: it identifies the entry and is
// good for logs and labels only. A server with different services is another
// Server bean, named after its own entry.
type Server interface {
	Build(ctx context.Context, name string, config Config, runtime *inbound.Runtime) (*Instance, error)
}

// Instance is what a gRPC server serves with: the native *grpc.Server, built
// from Config (sizes, timeouts, keepalive, TLS), and the address it listens
// on.
type Instance struct {
	Addr string
	GRPC *grpc.Server
}

// NewInstance builds the standard [Instance]: a *grpc.Server with
// [Config.ServerOptions] applied. It registers no service; a Server bean
// calls it and registers what the application owns. Invalid TLS
// configuration fails construction.
func NewInstance(config Config) (*Instance, error) {
	opts, err := config.ServerOptions()
	if err != nil {
		return nil, err
	}
	return &Instance{Addr: config.Addr, GRPC: grpc.NewServer(opts...)}, nil
}

// ServerStarter adapts a gRPC [Instance] to the Go-Spring server lifecycle.
type ServerStarter struct {
	name     string
	instance *Instance
}

// NewServerStarter wraps a gRPC [Instance] for the Go-Spring lifecycle.
func NewServerStarter(name string, instance *Instance) *ServerStarter {
	return &ServerStarter{name: name, instance: instance}
}

// Run binds the listener immediately and serves after Go-Spring signals readiness.
func (s *ServerStarter) Run(ctx context.Context, sig gs.ReadySignal) error {
	addr := s.instance.Addr
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return errutil.Explain(err, "grpc: listen on %s", addr)
	}
	<-sig.TriggerAndWait()

	log.Info(ctx, serverTag, "grpc server starting",
		log.String("name", s.name), log.String("addr", addr))

	if err = s.instance.GRPC.Serve(ln); err != nil {
		log.Error(ctx, serverTag, err, "grpc server failed",
			log.String("name", s.name), log.String("addr", addr))
		return errutil.Explain(err, "grpc: serve server %q", s.name)
	}
	return nil
}

// Stop gracefully stops the gRPC server.
func (s *ServerStarter) Stop(ctx context.Context) error {
	log.Info(ctx, serverTag, "grpc server shutting down",
		log.String("name", s.name), log.String("addr", s.instance.Addr))
	s.instance.GRPC.GracefulStop()
	return nil
}

var _ gs.Server = (*ServerStarter)(nil)
