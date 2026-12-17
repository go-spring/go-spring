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

package StarterKitex

import (
	"context"

	"github.com/cloudwego/kitex/server"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/errutil"
)

// Server adapts a Kitex server.Server to the Go-Spring server lifecycle. A
// [Driver] builds it and returns it ready to serve; the standard assembly is
// [DefaultDriver.CreateServer].
type Server struct {
	addr string
	name string
	svr  server.Server
	done chan struct{}
}

// NewServer builds the Kitex server from c — [Config.ServerOptions] first,
// then any opts handed in — and returns it wrapped for the Go-Spring
// lifecycle, no service registered. It is what [DefaultDriver.CreateServer]
// returns, and the building block of the REPLACE shape of [Driver]: a driver
// that needs native server.Options (a TLS listener, a registry, a tracer, a
// suite, middleware) calls this with them and registers its services on
// [Server.Server].
//
// An unresolvable Addr is a construction error, so a bad address stops
// startup instead of surfacing on the first call.
func NewServer(c Config, opts ...server.Option) (*Server, error) {
	configured, err := c.ServerOptions()
	if err != nil {
		return nil, err
	}
	svr := server.NewServer(append(configured, opts...)...)
	return &Server{addr: c.Addr, name: c.Name, svr: svr, done: make(chan struct{})}, nil
}

// Server returns the native server, for registering services inside a
// [Driver] — the same server.Server value kitex's generated RegisterService
// functions take.
func (s *Server) Server() server.Server { return s.svr }

var _ gs.Server = (*Server)(nil)

// Run serves after Go-Spring signals readiness and blocks until the server
// exits or Stop is called. Kitex binds the listener inside Run, so a port
// conflict surfaces here rather than at construction.
func (s *Server) Run(ctx context.Context, sig gs.ReadySignal) error {
	<-sig.TriggerAndWait()
	log.Info(ctx, log.TagAppDef, "kitex server starting", log.String("addr", s.addr))
	errCh := make(chan error, 1)
	go func() { errCh <- s.svr.Run() }()
	select {
	case err := <-errCh:
		if err != nil {
			log.Error(ctx, log.TagAppDef, err, "kitex server failed", log.String("addr", s.addr))
			return errutil.Explain(err, "failed to serve on %s", s.addr)
		}
		log.Debug(ctx, log.TagAppDef, "kitex server stopped", nil)
		return nil
	case <-s.done:
		return nil
	}
}

// Stop stops the Kitex server. Kitex's Stop is a one-shot that only acts on a
// server whose Run has already bound its listener, so Stop must be called
// after Run has started serving, which is the Go-Spring lifecycle order.
func (s *Server) Stop(ctx context.Context) error {
	log.Info(ctx, log.TagAppDef, "kitex server shutting down", log.String("addr", s.addr))
	err := s.svr.Stop()
	close(s.done)
	return err
}
