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

// RegisterFunc registers the application's services on the server. It is the
// only code seam and it is required: a configured server without one fails at
// startup instead of silently serving nothing. What the services need arrives
// through the constructor that produces the function, whose parameters are
// injected:
//
//	gs.Provide(func(repo *Repo) StarterKitex.RegisterFunc {
//		return func(name string, s server.Server) error {
//			return echoservice.RegisterService(s, &EchoServiceImpl{repo: repo})
//		}
//	})
//
// name is the configured service name. There is one server per process, and a
// process that serves several Kitex services registers them all from it.
type RegisterFunc func(name string, s server.Server) error

// OptionsFunc returns the native server options the starter appends after
// [Config.ServerOptions]. It is the second extension point: TLS listeners,
// registries, tracers, suites and middleware are native server.Option values,
// so they live here rather than in a starter key.
//
// The starter registers a no-op default through gs.OnMissingBean, so an
// application that needs none contributes nothing; one that needs any provides
// its own bean, which replaces the default.
type OptionsFunc func(c Config) ([]server.Option, error)

// Server adapts a Kitex server.Server to the Go-Spring server lifecycle.
type Server struct {
	addr string
	name string
	svr  server.Server
	done chan struct{}
}

// newServer builds the Kitex server and hands it to the application's
// [RegisterFunc]. It applies the configured options first, then the
// application's [OptionsFunc], then serves the services r registers.
//
// An unresolvable Addr, an error from the [OptionsFunc] or an error from
// [RegisterFunc] is a construction error, so a bad address or a failing
// registration stops startup instead of surfacing on the first call.
func newServer(c Config, opt OptionsFunc, r RegisterFunc) (*Server, error) {
	opts, err := c.ServerOptions()
	if err != nil {
		return nil, err
	}
	extra, err := opt(c)
	if err != nil {
		return nil, errutil.Explain(err, "kitex: build server options")
	}
	svr := server.NewServer(append(opts, extra...)...)
	if err := r(c.Name, svr); err != nil {
		return nil, errutil.Explain(err, "failed to register services on the kitex server")
	}
	return &Server{addr: c.Addr, name: c.Name, svr: svr, done: make(chan struct{})}, nil
}

var _ gs.Server = (*Server)(nil)

// Run serves after Go-Spring signals readiness and blocks until the server
// exits or Stop is called. Kitex binds the listener inside Run, so a port
// conflict surfaces here rather than at construction.
func (s *Server) Run(ctx context.Context, sig gs.ReadySignal) error {
	<-sig.TriggerAndWait()
	// The listening address rides on the context: every line this server logs
	// about its own lifecycle carries it without repeating it.
	ctx = log.WithFields(ctx, log.String("addr", s.addr))
	log.Info(ctx, log.TagAppDef, "kitex server starting", log.String("addr", s.addr))
	errCh := make(chan error, 1)
	go func() { errCh <- s.svr.Run() }()
	select {
	case err := <-errCh:
		if err != nil {
			log.Error(ctx, log.TagAppDef, err, "kitex server failed")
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
