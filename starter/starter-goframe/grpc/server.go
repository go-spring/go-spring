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
	"go-spring.org/stdlib/errutil"
	"google.golang.org/grpc"
)

// RegisterFunc registers the application's services on this server, after the
// starter has built the *grpcx.GrpcServer from Config and before it serves. It
// is required: a configured entry without one fails at startup instead of
// silently serving nothing.
//
// It is called once per ${spring.goframe-grpc.<name>} entry, and name is that
// entry's name. Which bean an entry uses is explicit config, never a naming
// convention: the entry's ${register-func} key names it, and an empty key means
// the single RegisterFunc bean in the container (an error once several are
// registered). A single bean therefore serves every instance when its function
// dispatches on the name it is handed:
//
//	gs.Provide(func() StarterGoFrameGRPC.RegisterFunc {
//		return func(name string, s *StarterGoFrameGRPC.Server) error {
//			healthpb.RegisterHealthServer(s.GRPC(), health.NewServer())
//			return nil
//		}
//	})
//
// The server is built from [Config] (address, name).
type RegisterFunc func(name string, s *Server) error

// OptionsFunc optionally contributes native grpc.ServerOption values appended
// to the grpcx server config — the construction seam for interceptors and other
// options that must be set when the server is built. When no OptionsFunc bean
// is registered, no extra options are passed. An error stops construction.
type OptionsFunc func(c Config) ([]grpc.ServerOption, error)

// Server adapts a goframe gRPC server to the Go-Spring server lifecycle.
type Server struct {
	svr      *grpcx.GrpcServer
	done     chan struct{}
	stopOnce sync.Once
}

// NewServer builds the *grpcx.GrpcServer from c, hands it to the application's
// [RegisterFunc], and returns the result ready to serve.
//
// An error from [RegisterFunc] is a construction error, so a failing
// registration stops startup instead of surfacing on the first request.
func NewServer(name string, c Config, opt OptionsFunc, r RegisterFunc) (*Server, error) {
	var extra []grpc.ServerOption
	if opt != nil {
		var err error
		extra, err = opt(c)
		if err != nil {
			return nil, errutil.Explain(err, "goframe grpc: build server options")
		}
	}
	cfg := c.GrpcServerConfig()
	cfg.Options = append(cfg.Options, extra...)
	s := &Server{svr: grpcx.Server.New(cfg), done: make(chan struct{})}
	if err := r(name, s); err != nil {
		return nil, errutil.Explain(err, "goframe grpc: register services on server %q", name)
	}
	log.Debug(context.Background(), log.TagAppDef, "create goframe gRPC server success", func() []log.Field {
		return []log.Field{log.String("name", name), log.String("addr", c.Addr)}
	})
	return s, nil
}

// GRPC returns the native registrar, for registering services inside a
// [RegisterFunc].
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
