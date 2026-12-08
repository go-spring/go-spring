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

package StarterTRPC

import (
	"context"
	"math"

	"go-spring.org/log"
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/netutil"
	trpc "trpc.group/trpc-go/trpc-go"
	"trpc.group/trpc-go/trpc-go/server"
)

// ServiceRegister binds a service handler onto a tRPC server.Server. This
// function type keeps Server service-agnostic: it drives the lifecycle while
// each service supplies its own register, typically wrapping the generated
// xxx.RegisterXxxServiceService.
type ServiceRegister func(s *server.Server)

// Server adapts a tRPC server.Server to the Go-Spring server lifecycle.
// tRPC's own Serve() blocks and owns the process; here the server implements
// gs.Server so Go-Spring drives startup and graceful shutdown alongside every
// other managed server.
//
// NOTE on signals: tRPC's server.Serve() installs its own OS signal handlers
// (SIGINT/SIGTERM/SIGSEGV/SIGUSR2). It co-exists with Go-Spring's lifecycle —
// Go-Spring's shutdown calls Stop(), which invokes server.Close(nil) to close
// the server's internal closeCh and unblock Serve. A direct SIGTERM is caught
// by both, which is harmless: whichever path fires first tears the server
// down.
type Server struct {
	cfg  Config
	reg  ServiceRegister
	svr  *server.Server
	done chan struct{}
}

// NewServer builds the tRPC server from a programmatic *trpc.Config (no
// trpc_go.yaml) built from cfg, then hands it to reg. NewServerWithConfig
// repairs defaults and builds the service; plugin setup is intentionally left
// out (this direct-connect component uses no naming/registry plugins).
func NewServer(cfg Config, reg ServiceRegister) (*Server, error) {
	host, port, err := netutil.SplitHostPort(cfg.Addr)
	if err != nil {
		return nil, errutil.Explain(err, "failed to parse addr %s", cfg.Addr)
	}
	if port > math.MaxUint16 {
		return nil, errutil.Explain(nil, "failed to parse port from addr %s: exceeds 65535", cfg.Addr)
	}

	tcfg := &trpc.Config{}
	tcfg.Server.Service = []*trpc.ServiceConfig{
		{
			Name:     cfg.Name,
			IP:       host,
			Port:     uint16(port),
			Network:  cfg.Network,
			Protocol: cfg.Protocol,
		},
	}
	svr := trpc.NewServerWithConfig(tcfg)
	reg(svr)

	log.Debug(context.Background(), log.TagAppDef, "create trpc server success", func() []log.Field {
		return []log.Field{
			log.String("addr", cfg.Addr),
			log.String("service", cfg.Name),
			log.String("network", cfg.Network),
			log.String("protocol", cfg.Protocol),
		}
	})
	return &Server{cfg: cfg, reg: reg, svr: svr, done: make(chan struct{})}, nil
}

// Run starts serving once Go-Spring signals readiness. server.Serve blocks
// internally, so it runs in a goroutine while Run parks on the done channel;
// Stop closes the server and done to hand control back to Go-Spring.
func (s *Server) Run(ctx context.Context, sig gs.ReadySignal) error {
	// The listening address rides on the context: every line this server logs
	// about its own lifecycle carries it without repeating it.
	ctx = log.WithFields(ctx, log.String("addr", s.cfg.Addr))

	<-sig.TriggerAndWait()

	log.Info(ctx, log.TagAppDef, "trpc server starting")
	errCh := make(chan error, 1)
	go func() {
		// Serve binds the listener and blocks until Close/ a signal.
		errCh <- s.svr.Serve()
	}()

	select {
	case err := <-errCh:
		if err != nil {
			log.Error(ctx, log.TagAppDef, err, "trpc server failed")
			return errutil.Explain(err, "failed to serve on %s", s.cfg.Addr)
		}
		log.Debug(ctx, log.TagAppDef, "trpc server stopped", nil)
		return nil
	case <-s.done:
		return nil
	}
}

// Stop closes the underlying tRPC server, which unblocks Serve, then
// signals Run to return so Go-Spring can complete shutdown. tRPC's Close takes
// no context, so ctx only tags the shutdown log.
func (s *Server) Stop(ctx context.Context) error {
	log.Info(ctx, log.TagAppDef, "trpc server shutting down",
		log.String("addr", s.cfg.Addr))
	if s.svr != nil {
		_ = s.svr.Close(nil)
	}
	close(s.done)
	return nil
}
