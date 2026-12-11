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

// Package StarterTRPC runs a tRPC server as a Go-Spring starter bean: the
// application configures everything in its own trpc_go.yaml, contributes a
// [RegisterFunc] to register its services, and the starter starts the file the
// way trpc.NewServer does.
package StarterTRPC

import (
	"context"

	"go-spring.org/log"
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/errutil"
	"go.uber.org/automaxprocs/maxprocs"
	trpc "trpc.group/trpc-go/trpc-go"
	trpclog "trpc.group/trpc-go/trpc-go/log"
	"trpc.group/trpc-go/trpc-go/server"
)

// RegisterFunc registers the application's services on the server, after the
// trpc_go.yaml is loaded and before the server serves. Its signature is fixed:
// the server alone. What the services need arrives through the constructor
// that produces it, whose parameters are injected:
//
//	gs.Provide(func(repo *Repo) StarterTRPC.RegisterFunc {
//		return func(s *StarterTRPC.Server) error {
//			greet.RegisterGreetServiceService(s, &GreetServiceImpl{repo: repo})
//			return nil
//		}
//	})
//
// A plain function value works too, with nothing injected. There is one per
// process, like the server: a process that serves several tRPC services
// registers them all from it.
type RegisterFunc func(s *Server) error

// Server adapts a tRPC server.Server to the Go-Spring server lifecycle.
// tRPC's own Serve() blocks and owns the process; here the server implements
// gs.Server so Go-Spring drives startup and graceful shutdown alongside every
// other managed server.
//
// The native server is embedded, so a [RegisterFunc] registers its services
// on the *Server exactly as they would go on what trpc.NewServer returns.
//
// NOTE on signals: tRPC's Serve() installs its own OS signal handlers, which
// coexist with Go-Spring's. Go-Spring's shutdown calls Stop() and closes the
// server; a direct SIGTERM is caught by both paths, and whichever fires first
// tears the server down.
type Server struct {
	*server.Server
	done chan struct{}
}

// NewServer builds the [Server] from the trpc_go.yaml that c names, hands it
// to the application's [RegisterFunc], and returns it ready to serve.
//
// It runs the startup sequence of trpc.NewServer: load the file, publish it as
// the global Config, set plugins up, register the client backends, size
// GOMAXPROCS to the container, build the server — plugins, the client
// backends and the named filters included — then call r on it. Server options
// override the file, as they do upstream. The plugins are closed when the
// server closes.
//
// It differs from trpc.NewServer in how it fails: where that panics, this
// returns the error, so a bad file, a plugin or filter named but never
// imported, or an error from r is a construction error instead of a crash.
//
// tRPC-Go holds one global Config per process: a second call loads its file
// over the first one's, so the last one owns the plugins, the client backends
// and the global section the framework reads.
func NewServer(c Config, r RegisterFunc, opt ...server.Option) (*Server, error) {
	svr, closePlugins, err := load(c, opt...)
	if err != nil {
		return nil, err
	}
	svr.RegisterOnShutdown(func() {
		if err := closePlugins(); err != nil {
			trpclog.Errorf("failed to close the plugins of %s, err: %s", c.Conf, err)
		}
	})

	s := &Server{Server: svr, done: make(chan struct{})}
	if err := r(s); err != nil {
		return nil, errutil.Explain(err, "failed to register services on the trpc server")
	}
	return s, nil
}

// SetupFunc is what an application that serves nothing contributes: it runs
// once the trpc_go.yaml is loaded — plugins set up, client backends
// registered — and is where the application calls tRPC services, the way a
// request handler would. It is for a process that only calls: a job, a
// one-off tool, a consumer in a test.
//
//	gs.Provide(func() StarterTRPC.SetupFunc {
//		return func() error {
//			rsp, err := greet.NewGreeterClientProxy().SayHi(ctx, req)
//			...
//		}
//	})
//
// A process that serves uses [RegisterFunc] instead; the server loads the
// file for it.
type SetupFunc func() error

// Framework is the loaded trpc_go.yaml of a process that serves nothing: the
// global Config is published and the plugins are set up for as long as the
// process runs.
type Framework struct{}

// NewFramework loads the trpc_go.yaml that c names and calls the
// application's [SetupFunc]. It fails like [NewServer] does, plus on an
// error from s.
func NewFramework(c Config, s SetupFunc) (*Framework, error) {
	_, closePlugins, err := load(c)
	if err != nil {
		return nil, err
	}
	if err := s(); err != nil {
		_ = closePlugins()
		return nil, errutil.Explain(err, "trpc setup failed")
	}
	gs.RegisterStopper("trpc-plugins", func(context.Context) error { return closePlugins() })
	return &Framework{}, nil
}

// load runs the startup sequence of trpc.NewServer up to the server: load
// the file, publish it as the global Config, set plugins up, register the
// client backends, size GOMAXPROCS to the container and build the server.
// It returns the server and the function that closes the plugins, which the
// caller arranges to run when the process is done.
func load(c Config, opt ...server.Option) (*server.Server, func() error, error) {
	cfg, err := trpc.LoadConfig(c.Conf)
	if err != nil {
		return nil, nil, errutil.Explain(err, "failed to load %s", c.Conf)
	}
	trpc.SetGlobalConfig(cfg)

	closePlugins, err := trpc.SetupPlugins(cfg.Plugins)
	if err != nil {
		return nil, nil, errutil.Explain(err, "failed to setup the plugins of %s", c.Conf)
	}
	if err := trpc.SetupClients(&cfg.Client); err != nil {
		_ = closePlugins()
		return nil, nil, errutil.Explain(err, "failed to setup the clients of %s", c.Conf)
	}
	_, _ = maxprocs.Set(maxprocs.Logger(trpclog.Debugf))

	// trpc.NewServerWithConfig panics on a filter named in the file but never
	// registered: that panic is the construction error.
	svr, err := func() (svr *server.Server, err error) {
		defer func() {
			if p := recover(); p != nil {
				svr, err = nil, errutil.Explain(nil, "%v", p)
			}
		}()
		return trpc.NewServerWithConfig(cfg, opt...), nil
	}()
	if err != nil {
		_ = closePlugins()
		return nil, nil, err
	}
	return svr, closePlugins, nil
}

// serverTag tags this starter's own lifecycle logs, so they are routed and
// filtered apart from the application's events.
var serverTag = log.RegisterAppTag("trpc", "server")

// Run starts serving once Go-Spring signals readiness. Serve blocks
// internally, so it runs in a goroutine while Run parks until the server
// exits or Stop is called.
func (s *Server) Run(ctx context.Context, sig gs.ReadySignal) error {
	<-sig.TriggerAndWait()

	log.Info(ctx, serverTag, "trpc server starting")
	errCh := make(chan error, 1)
	go func() {
		// Serve binds the listener and blocks until Close/ a signal.
		errCh <- s.Serve()
	}()

	select {
	case err := <-errCh:
		if err != nil {
			log.Error(ctx, serverTag, err, "trpc server failed")
			return errutil.Explain(err, "failed to serve trpc")
		}
		log.Debug(ctx, serverTag, "trpc server stopped", nil)
		return nil
	case <-s.done:
		return nil
	}
}

// Stop closes the tRPC server, which closes the plugins the file set up and
// unblocks Serve, then signals Run to return so Go-Spring can complete
// shutdown. tRPC's Close takes no context and returns no error worth acting
// on, so ctx only tags the shutdown log.
func (s *Server) Stop(ctx context.Context) error {
	log.Info(ctx, serverTag, "trpc server shutting down")
	_ = s.Close(nil)
	close(s.done)
	return nil
}
