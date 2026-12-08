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
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	"google.golang.org/grpc"
)

// ServiceRegister binds a service handler onto the raw *grpc.Server that the
// grpcx server wraps, typically wrapping the generated
// xxx.RegisterXxxServiceServer. It keeps Server service-agnostic.
type ServiceRegister func(s grpc.ServiceRegistrar)

// Server wraps a grpcx.GrpcServer so it satisfies gs.Server. The stock grpcx
// pattern is a blocking s.Run() in main(); here Go-Spring drives startup and
// graceful shutdown.
type Server struct {
	svr  *grpcx.GrpcServer
	done chan struct{}
}

// NewServer builds the grpcx server from cfg and binds the service handler
// onto the underlying *grpc.Server through reg. The server is bare: no
// interceptors, no registry — grpcx reads the global gsvc registry at
// construction, so an application that wants etcd registration sets it
// natively before this is called.
func NewServer(cfg Config, reg ServiceRegister) (*Server, error) {
	grpcCfg := grpcx.Server.NewConfig()
	grpcCfg.Name = cfg.Name
	grpcCfg.Address = cfg.Addr

	s := grpcx.Server.New(grpcCfg)
	reg(s.Server)

	log.Debug(context.Background(), log.TagAppDef, "create goframe grpc server success", func() []log.Field {
		return []log.Field{
			log.String("name", cfg.Name),
			log.String("addr", cfg.Addr),
		}
	})
	return &Server{svr: s, done: make(chan struct{})}, nil
}

// Run starts serving once Go-Spring signals readiness. grpcx.Server.Start is
// non-blocking (it binds the listener and spawns Serve in a goroutine), so Run
// blocks on done until Stop is called.
//
// Note: grpcx.Server.Run installs its own gproc signal handler, which would
// fight Go-Spring's signal handling. Using Start + park-on-done keeps shutdown
// owned by the Go-Spring lifecycle.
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
	log.Info(ctx, log.TagAppDef, "goframe grpc server shutting down")
	s.svr.Stop()
	close(s.done)
	return nil
}
