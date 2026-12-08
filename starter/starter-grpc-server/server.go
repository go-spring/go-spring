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
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/keepalive"
)

// ServiceRegister registers services on the grpc.Server the server is about
// to serve. It receives a bare *grpc.Server (no interceptor, no health
// service), so the application owns the whole chain, recovery included.
type ServiceRegister func(svr *grpc.Server)

// Server adapts a grpc.Server to the Go-Spring server lifecycle.
type Server struct {
	cfg Config
	reg ServiceRegister
	// opts are the caller's grpc.ServerOption values, applied after the
	// transport options built from cfg so they can add interceptors.
	opts []grpc.ServerOption
	svr  *grpc.Server
}

// NewServer translates cfg into transport grpc.ServerOption values, appends
// opts, builds the grpc.Server and hands it to reg. It returns an error when
// the TLS block is misconfigured, so the server fails at construction instead
// of at startup.
func NewServer(cfg Config, reg ServiceRegister, opts ...grpc.ServerOption) (*Server, error) {
	s := &Server{cfg: cfg, reg: reg, opts: opts}
	svr, err := s.newGRPCServer()
	if err != nil {
		return nil, err
	}
	log.Debug(context.Background(), log.TagAppDef, "create grpc server success", func() []log.Field {
		return []log.Field{
			log.String("addr", cfg.Addr), log.Bool("tls", cfg.TLS.Enabled),
			log.String("connection_timeout", cfg.ConnectionTimeout.String()),
		}
	})
	s.svr = svr
	return s, nil
}

// buildOptions translates the bound Config into grpc.ServerOption values and
// appends the caller's options last.
func (s *Server) buildOptions() ([]grpc.ServerOption, error) {
	var opts []grpc.ServerOption
	if s.cfg.ConnectionTimeout > 0 {
		opts = append(opts, grpc.ConnectionTimeout(s.cfg.ConnectionTimeout))
	}
	if s.cfg.MaxRecvMsgSize > 0 {
		opts = append(opts, grpc.MaxRecvMsgSize(s.cfg.MaxRecvMsgSize))
	}
	if s.cfg.MaxSendMsgSize > 0 {
		opts = append(opts, grpc.MaxSendMsgSize(s.cfg.MaxSendMsgSize))
	}
	if s.cfg.MaxConcurrentStreams > 0 {
		opts = append(opts, grpc.MaxConcurrentStreams(s.cfg.MaxConcurrentStreams))
	}

	ka := s.cfg.Keepalive
	if ka.Time > 0 || ka.Timeout > 0 || ka.MaxConnectionIdle > 0 || ka.MaxConnectionAge > 0 {
		opts = append(opts, grpc.KeepaliveParams(keepalive.ServerParameters{
			Time:              ka.Time,
			Timeout:           ka.Timeout,
			MaxConnectionIdle: ka.MaxConnectionIdle,
			MaxConnectionAge:  ka.MaxConnectionAge,
		}))
	}

	if s.cfg.TLS.Enabled {
		tlsCfg, err := s.cfg.TLS.BuildServer()
		if err != nil {
			return nil, errutil.Explain(err, "grpc: build TLS")
		}
		opts = append(opts, grpc.Creds(credentials.NewTLS(tlsCfg)))
	}
	return append(opts, s.opts...), nil
}

// newGRPCServer builds the bare *grpc.Server and lets the application
// register its services on it.
func (s *Server) newGRPCServer() (*grpc.Server, error) {
	opts, err := s.buildOptions()
	if err != nil {
		return nil, err
	}
	svr := grpc.NewServer(opts...)
	s.reg(svr)
	return svr, nil
}

// Run binds the listener immediately (a port conflict fails startup) and
// serves after Go-Spring signals readiness.
func (s *Server) Run(ctx context.Context, sig gs.ReadySignal) error {
	// The listening address rides on the context: every line this server logs
	// about its own lifecycle carries it without repeating it.
	ctx = log.WithFields(ctx, log.String("addr", s.cfg.Addr))

	listener, err := net.Listen("tcp", s.cfg.Addr)
	if err != nil {
		log.Error(ctx, log.TagAppDef, err, "grpc server failed to listen")
		return errutil.Explain(err, "failed to listen on %s", s.cfg.Addr)
	}
	<-sig.TriggerAndWait()
	log.Info(ctx, log.TagAppDef, "grpc server starting")
	if err = s.svr.Serve(listener); err != nil && !errutil.IsServerClosed(err) {
		log.Error(ctx, log.TagAppDef, err, "grpc server failed")
		return errutil.Explain(err, "failed to serve on %s", s.cfg.Addr)
	}
	log.Debug(ctx, log.TagAppDef, "grpc server stopped", nil)
	return nil
}

// Stop gracefully stops the underlying gRPC server. grpc's GracefulStop
// takes no context, so ctx only tags the shutdown log.
func (s *Server) Stop(ctx context.Context) error {
	log.Info(ctx, log.TagAppDef, "grpc server shutting down",
		log.String("addr", s.cfg.Addr))
	s.svr.GracefulStop()
	return nil
}
