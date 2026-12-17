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

// Server adapts a grpc.Server to the Go-Spring server lifecycle. A [Driver]
// builds it and returns it ready to serve; the standard assembly is
// [DefaultDriver.CreateServer].
type Server struct {
	name string
	addr string
	svr  *grpc.Server
}

// NewServer wraps an already-built *grpc.Server in the Go-Spring server
// lifecycle — the building block of the REPLACE shape of [Driver], and what
// [DefaultDriver.CreateServer] uses once the standard options are applied. A
// driver that adds interceptors or other grpc.ServerOptions calls
// [Config.ServerOptions], appends its own, builds the *grpc.Server and passes
// it here, then registers its services on [Server.GRPC]. Run binds addr and
// serves; Stop calls GracefulStop.
func NewServer(name, addr string, svr *grpc.Server) *Server {
	return &Server{name: name, addr: addr, svr: svr}
}

// GRPC returns the native server, for registering services inside a
// [Driver].
func (s *Server) GRPC() *grpc.Server { return s.svr }

// Run binds the listener immediately (a port conflict fails startup) and
// serves after Go-Spring signals readiness.
func (s *Server) Run(ctx context.Context, sig gs.ReadySignal) error {
	listener, err := net.Listen("tcp", s.addr)
	if err != nil {
		log.Error(ctx, log.TagAppDef, err, "grpc server failed to listen", log.String("name", s.name), log.String("addr", s.addr))
		return errutil.Explain(err, "failed to listen on %s", s.addr)
	}
	<-sig.TriggerAndWait()
	log.Info(ctx, log.TagAppDef, "grpc server starting", log.String("name", s.name), log.String("addr", s.addr))
	if err = s.svr.Serve(listener); err != nil && !errutil.IsServerClosed(err) {
		log.Error(ctx, log.TagAppDef, err, "grpc server failed", log.String("name", s.name), log.String("addr", s.addr))
		return errutil.Explain(err, "failed to serve on %s", s.addr)
	}
	log.Debug(ctx, log.TagAppDef, "grpc server stopped", nil)
	return nil
}

// Stop gracefully stops the underlying gRPC server. grpc's GracefulStop
// takes no context, so ctx only tags the shutdown log.
func (s *Server) Stop(ctx context.Context) error {
	log.Info(ctx, log.TagAppDef, "grpc server shutting down", log.String("name", s.name), log.String("addr", s.addr))
	s.svr.GracefulStop()
	return nil
}
