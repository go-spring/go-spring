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

package StarterDubbo

import (
	"context"
	"net"
	"strconv"

	dubbo "dubbo.apache.org/dubbo-go/v3"
	"dubbo.apache.org/dubbo-go/v3/protocol"
	"dubbo.apache.org/dubbo-go/v3/server"
	// The imports package registers dubbo-go's protocol/registry plugins; the
	// library owns it so the configured protocol works without the application
	// knowing about it. The application's registry choice still needs the
	// matching plugin, which comes with the option it passes.
	_ "dubbo.apache.org/dubbo-go/v3/imports"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/errutil"
)

// ServiceRegister registers services on a dubbo-go server.Server.
type ServiceRegister func(svr *server.Server) error

// Server adapts a dubbo-go server to the Go-Spring server lifecycle.
type Server struct {
	addr string
	svr  *server.Server
	done chan struct{}
}

// NewServer builds a dubbo-go instance named cfg.Name with one protocol
// bound to cfg.Addr, creates the server from it and applies reg. opts are
// appended after the instance's own options, so the application's registry,
// metrics, tracing and shutdown settings take precedence. The address and the
// port are validated here so a bad one fails at construction.
func NewServer(cfg Config, reg ServiceRegister, opts ...dubbo.InstanceOption) (*Server, error) {
	host, portStr, err := net.SplitHostPort(cfg.Addr)
	if err != nil {
		return nil, errutil.Explain(err, "dubbo: addr %q", cfg.Addr)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port < 1 || port > 65535 {
		return nil, errutil.Explain(nil, "dubbo: addr %q: port must be 1..65535", cfg.Addr)
	}
	// A zero Protocol means the documented default, so a Config literal without
	// the tag machinery behaves like a bound one.
	if cfg.Protocol == "" {
		cfg.Protocol = "tri"
	}

	insOpts := []dubbo.InstanceOption{
		dubbo.WithName(cfg.Name),
		dubbo.WithProtocol(
			protocol.WithID(cfg.Protocol),
			protocol.WithProtocol(cfg.Protocol),
			protocol.WithIp(host),
			protocol.WithPort(port),
		),
	}
	insOpts = append(insOpts, opts...)
	ins, err := dubbo.NewInstance(insOpts...)
	if err != nil {
		return nil, errutil.Explain(err, "dubbo: create instance")
	}
	svr, err := ins.NewServer()
	if err != nil {
		return nil, errutil.Explain(err, "dubbo: create server")
	}
	if err := reg(svr); err != nil {
		return nil, errutil.Explain(err, "dubbo: register service")
	}

	log.Debug(context.Background(), log.TagAppDef, "create dubbo server success", func() []log.Field {
		return []log.Field{
			log.String("addr", cfg.Addr), log.String("name", cfg.Name), log.String("protocol", cfg.Protocol),
		}
	})
	return &Server{addr: cfg.Addr, svr: svr, done: make(chan struct{})}, nil
}

// Run serves after Go-Spring signals readiness and blocks until Serve fails or
// Stop is called. dubbo-go's Serve never returns on its own, so an error here
// means the export or the listener failed.
func (s *Server) Run(ctx context.Context, sig gs.ReadySignal) error {
	<-sig.TriggerAndWait()
	ctx = log.WithFields(ctx, log.String("addr", s.addr))
	log.Info(ctx, log.TagAppDef, "dubbo server starting")
	errCh := make(chan error, 1)
	go func() {
		errCh <- s.svr.Serve()
	}()
	select {
	case err := <-errCh:
		log.Error(ctx, log.TagAppDef, err, "dubbo server failed")
		return errutil.Explain(err, "failed to serve dubbo server")
	case <-s.done:
		log.Debug(ctx, log.TagAppDef, "dubbo server stopped", nil)
		return nil
	}
}

// Stop signals Run to return so Go-Spring can complete its shutdown sequence.
// dubbo-go's server has no context-aware stop; its own shutdown hooks (the
// graceful_shutdown option) handle in-flight requests, so ctx is only used for
// logging.
func (s *Server) Stop(ctx context.Context) error {
	log.Info(ctx, log.TagAppDef, "dubbo server shutting down", log.String("addr", s.addr))
	close(s.done)
	return nil
}
