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

package StarterKratosGRPC

import (
	"context"

	"github.com/go-kratos/kratos/v2"
	kgrpc "github.com/go-kratos/kratos/v2/transport/grpc"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/errutil"
)

// serverTag tags this starter's server logs.
var serverTag = log.RegisterAppTag("kratos_grpc", "server")

// Server is the bean that assembles a kratos gRPC [Instance]. Every entry
// spring.kratos-grpc.<name> requires exactly one Server bean, named <name>;
// [NewInstance] is the standard assembly an application's Server bean builds
// on.
//
// The name a Server receives is OPAQUE: it identifies the entry and is
// good for logs and labels only. A server with different services is another
// Server bean, named after its own entry.
type Server interface {
	Build(ctx context.Context, name string, config Config, runtime *inbound.Runtime) (*Instance, error)
}

// Instance is what a kratos gRPC server serves with: the native transport
// server, the kratos.App that runs it, and the address the app listens on.
type Instance struct {
	GRPC *kgrpc.Server
	App  *kratos.App
	Addr string
}

// NewInstance builds the standard [Instance]: a kgrpc.Server from
// [Config.ServerOptions] and a kratos.App carrying [Config.Name] and that
// server, plus any opts. It registers no service and installs no middleware;
// a Server bean calls it and adds what the application owns. Native
// kratos.Option values for the app, a registry say, go in opts. When
// [Config.TLS] is enabled, the server is built with kgrpc.TLSConfig; a block
// that cannot be built fails here.
func NewInstance(config Config, opts ...kratos.Option) (*Instance, error) {
	srvOpts := config.ServerOptions()
	if config.TLS.Enabled {
		tlsCfg, err := config.TLS.BuildServer()
		if err != nil {
			return nil, errutil.Explain(err, "kratos-grpc: build TLS")
		}
		srvOpts = append(srvOpts, kgrpc.TLSConfig(tlsCfg))
	}
	srv := kgrpc.NewServer(srvOpts...)
	appOpts := append([]kratos.Option{kratos.Name(config.Name), kratos.Server(srv)}, opts...)
	return &Instance{GRPC: srv, App: kratos.New(appOpts...), Addr: config.Addr}, nil
}

// ServerStarter adapts a kratos GRPC [Instance] to the Go-Spring server
// lifecycle.
type ServerStarter struct {
	name     string
	instance *Instance
}

var _ gs.Server = (*ServerStarter)(nil)

// NewServerStarter wraps a kratos GRPC [Instance] for the Go-Spring lifecycle.
func NewServerStarter(name string, instance *Instance) *ServerStarter {
	return &ServerStarter{name: name, instance: instance}
}

// Run starts the kratos.App once Go-Spring signals readiness and parks until
// Stop cancels it. A server that exited because it was shut down is a normal
// end, not a failure. kratos v2.9.2 swallows http.ErrServerClosed in its own
// transport Start, so the IsServerClosed guard below is defensive in case a
// future version surfaces it.
func (s *ServerStarter) Run(ctx context.Context, sig gs.ReadySignal) error {
	<-sig.TriggerAndWait()
	log.Info(ctx, serverTag, "kratos grpc server starting",
		log.String("name", s.name), log.String("addr", s.instance.Addr))
	err := s.instance.App.Run()
	if err == nil || errutil.IsServerClosed(err) {
		return nil
	}
	log.Error(ctx, serverTag, err, "kratos grpc server failed",
		log.String("name", s.name), log.String("addr", s.instance.Addr))
	return errutil.Explain(err, "kratos-grpc: serve server %q", s.name)
}

// Stop cancels the kratos.App, which stops its servers and makes Run return.
// App.Stop takes no context, so ctx only tags the shutdown log.
func (s *ServerStarter) Stop(ctx context.Context) error {
	log.Info(ctx, serverTag, "kratos grpc server shutting down",
		log.String("name", s.name), log.String("addr", s.instance.Addr))
	return s.instance.App.Stop()
}
