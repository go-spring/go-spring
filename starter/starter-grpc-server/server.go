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

// Server adapts a grpc.Server to the Go-Spring server lifecycle.
type Server struct {
	addr string
	svr  *grpc.Server
}

// NewServer wraps an assembled *grpc.Server listening on addr. It is how a
// Driver that REPLACES the standard assembly returns what it built.
func NewServer(addr string, svr *grpc.Server) *Server {
	return &Server{addr: addr, svr: svr}
}

// GRPC returns the native server, for a Driver that registers its services
// and installs interceptors on the standard assembly.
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
