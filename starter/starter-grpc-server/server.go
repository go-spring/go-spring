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

	"go-spring.org/log"
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/errutil"
	"google.golang.org/grpc"
)

// RegisterFunc registers the application's services on this server, after the
// starter has built the *grpc.Server from Config and before it serves. It is
// the switch that creates the server beans: without one there is nothing to
// serve, so the starter registers no gs.Server at all.
//
// It is called once per ${spring.grpc.<name>} entry, and name is that entry's
// name. Which bean an entry uses is explicit config, never a naming
// convention: the entry's ${register-func} key names it, and an empty key means
// the single RegisterFunc bean in the container (an error once several are
// registered). A single bean therefore serves every instance when its function
// dispatches on the name it is handed:
//
//	gs.Provide(func(svc *EchoService) StarterGRPCServer.RegisterFunc {
//		return func(name string, s *StarterGRPCServer.Server) error {
//			proto.RegisterEchoServiceServer(s.GRPC(), svc)
//			return nil
//		}
//	})
//
// The *grpc.Server is built from [Config] (sizes, keepalive, TLS).
type RegisterFunc func(name string, s *Server) error

// OptionsFunc contributes native grpc.ServerOption values appended after the
// configured ones — the construction seam for unary and stream interceptors and
// other options that must be set when the *grpc.Server is built. The starter
// registers a no-op default; an application bean of the same type replaces it
// (OnMissingBean). An error stops construction.
type OptionsFunc func(c Config) ([]grpc.ServerOption, error)

// Server adapts a grpc.Server to the Go-Spring server lifecycle.
type Server struct {
	addr string
	svr  *grpc.Server
}

// NewServer builds a *grpc.Server from c via [Config.ServerOptions], hands it to
// the application's [RegisterFunc], and returns it ready to serve.
//
// A misconfigured TLS block or an error from [RegisterFunc] is a construction
// error, so a bad configuration or a failing registration stops startup instead
// of surfacing on the first request.
func NewServer(name string, c Config, opt OptionsFunc, r RegisterFunc) (*Server, error) {
	opts, err := c.ServerOptions()
	if err != nil {
		return nil, err
	}
	extra, err := opt(c)
	if err != nil {
		return nil, errutil.Explain(err, "grpc: build server options")
	}
	svr := &Server{addr: c.Addr, svr: grpc.NewServer(append(opts, extra...)...)}
	if err := r(name, svr); err != nil {
		return nil, errutil.Explain(err, "grpc: register services on server %q", name)
	}
	log.Debug(context.Background(), log.TagAppDef, "create grpc server success", func() []log.Field {
		return []log.Field{log.String("name", name), log.String("addr", c.Addr)}
	})
	return svr, nil
}

// GRPC returns the native server, for registering services inside a
// [RegisterFunc].
func (s *Server) GRPC() *grpc.Server { return s.svr }

// Run binds the listener immediately (a port conflict fails startup) and
// serves after Go-Spring signals readiness.
func (s *Server) Run(ctx context.Context, sig gs.ReadySignal) error {
	// The listening address rides on the context: every line this server logs
	// about its own lifecycle carries it without repeating it.
	ctx = log.WithFields(ctx, log.String("addr", s.addr))

	listener, err := net.Listen("tcp", s.addr)
	if err != nil {
		log.Error(ctx, log.TagAppDef, err, "grpc server failed to listen")
		return errutil.Explain(err, "failed to listen on %s", s.addr)
	}
	<-sig.TriggerAndWait()
	log.Info(ctx, log.TagAppDef, "grpc server starting", log.String("addr", s.addr))
	if err = s.svr.Serve(listener); err != nil && !errutil.IsServerClosed(err) {
		log.Error(ctx, log.TagAppDef, err, "grpc server failed")
		return errutil.Explain(err, "failed to serve on %s", s.addr)
	}
	log.Debug(ctx, log.TagAppDef, "grpc server stopped", nil)
	return nil
}

// Stop gracefully stops the underlying gRPC server. grpc's GracefulStop
// takes no context, so ctx only tags the shutdown log.
func (s *Server) Stop(ctx context.Context) error {
	log.Info(ctx, log.TagAppDef, "grpc server shutting down", log.String("addr", s.addr))
	s.svr.GracefulStop()
	return nil
}
