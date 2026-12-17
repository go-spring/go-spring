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
	"sync"

	"github.com/gogf/gf/contrib/rpc/grpcx/v2"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	"google.golang.org/grpc"
)

// Server adapts a goframe gRPC server to the Go-Spring server lifecycle. A [Driver] builds it and returns
// it ready to serve; the standard assembly is [DefaultDriver.CreateServer].
type Server struct {
	svr      *grpcx.GrpcServer
	done     chan struct{}
	stopOnce sync.Once
}

// NewServer builds the *grpcx.GrpcServer from c, with any opts appended after
// the ones [Config.GrpcServerConfig] derives, and returns it wrapped for the
// Go-Spring lifecycle, no service registered — the building block of [Driver],
// and what [DefaultDriver.CreateServer] returns. A driver registers its
// services on [Server.GRPC]; one that needs grpc.ServerOptions calls this with
// them. The name is the entry's, for logs.
func NewServer(name string, c Config, opts ...grpc.ServerOption) (*Server, error) {
	cfg := c.GrpcServerConfig()
	cfg.Options = append(cfg.Options, opts...)
	log.Debug(context.Background(), log.TagAppDef, "create goframe gRPC server success", func() []log.Field {
		return []log.Field{log.String("name", name), log.String("addr", c.Addr)}
	})
	return &Server{svr: grpcx.Server.New(cfg), done: make(chan struct{})}, nil
}

// GRPC returns the native registrar, for registering services inside a
// [Driver].
func (s *Server) GRPC() grpc.ServiceRegistrar { return s.svr.Server }

// Run starts serving once Go-Spring signals readiness. grpcx.Server.Start is
// non-blocking (it binds the listener and spawns Serve in a goroutine), so Run
// blocks on done until Stop is called.
//
// Note: grpcx.Start serves through grpcx.Run, which also installs grpcx's own
// gproc shutdown handler. That handler coexists with Go-Spring's: both paths
// call Stop, and grpc.Server.GracefulStop is safe to call more than once, so
// Go-Spring still decides when shutdown begins.
func (s *Server) Run(ctx context.Context, sig gs.ReadySignal) error {
	<-sig.TriggerAndWait()
	log.Info(ctx, log.TagAppDef, "goframe grpc server starting")
	s.svr.Start()
	<-s.done
	return nil
}

// Stop gracefully stops the underlying grpcx server (grpc.Server.GracefulStop)
// and unblocks Run. grpcx Stop takes no context, so ctx only tags the
// shutdown log.
func (s *Server) Stop(ctx context.Context) error {
	s.stopOnce.Do(func() {
		log.Info(ctx, log.TagAppDef, "goframe grpc server shutting down")
		s.svr.Stop()
		close(s.done)
	})
	return nil
}
