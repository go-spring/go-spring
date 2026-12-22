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

// Package StarterTRPC runs a tRPC server as a Go-Spring starter bean, exported
// as a gs.Server and named "trpc". The tRPC side is configured the tRPC-Go
// way, in a trpc_go.yaml file, and the starter translates none of it:
// listening, filters, the client backends, plugins and the admin server are
// all that file's. The starter starts the file the way trpc.NewServer does.
//
// # Configuration
//
// The family has one key, the path of the framework file:
//
//	spring.trpc.conf=trpc_go.yaml
//
// [Config] carries that path and nothing else.
//
// The file is loaded once per process, by the starter's module, as soon as
// spring.trpc is configured: the global Config is published, the plugins are
// set up, the client backends registered and GOMAXPROCS sized to the
// container — the startup sequence of trpc.NewServer up to the server. A
// process that only calls tRPC services needs nothing more; its proxies find
// their plugins and backends the way they do in a server.
//
// The process serves when the application provides a [Server] bean named
// "trpc"; there is no selection key, and without the bean no server exists.
// The bundled [NewInstance] is the standard assembly — the server the loaded
// file describes, no service registered — and is not registered as a bean.
// The application's Server bean calls it and registers its services on what
// comes back, the same calls it would make on what trpc.NewServer returns:
//
//	type apiServer struct{ repo *Repo }
//
//	func (s *apiServer) Build(ctx context.Context, name string, config Config, runtime *inbound.Runtime) (*Instance, error) {
//		instance, err := NewInstance()
//		if err != nil {
//			return nil, err
//		}
//		greet.RegisterGreetServiceService(instance, &GreetServiceImpl{repo: s.repo})
//		return instance, nil
//	}
//
//	gs.Provide(func(repo *Repo) Server { return &apiServer{repo} }).Name("trpc")
//
// The starter wraps the returned [Instance] as the [ServerStarter] bean
// "trpc", which owns the lifecycle.
//
// # Building the server
//
// [Server] is the one code seam, and it owns the full assembly. Services,
// admin commands and per-server tuning live on the embedded *server.Server of
// [Instance]; a Server bean that wants tRPC options overriding the file calls
// [NewInstance] with them (REPLACE of the option list), then registers its
// services on the result. The lifecycle contract is the starter's:
// [ServerStarter.Run] serves after the ready signal, [ServerStarter.Stop]
// closes. Never branch on the name a Server bean is handed.
//
// # Lifecycle
//
// A file that cannot be loaded, or a plugin named but never imported, fails
// the module before any bean is constructed. A filter named but never
// imported, or an error from the [Server] bean, fails at construction.
// [ServerStarter.Run] calls Serve in a goroutine after the readiness signal
// and parks until the server exits; [ServerStarter.Stop] closes the server,
// unblocks Serve and makes Run return. The plugins are closed by the stopper
// the module registered, after the servers have stopped.
//
// # Limits worth knowing
//
//   - One process, one file. tRPC-Go holds a single global Config per
//     process; a process that serves several tRPC services lists them under
//     the one file's server.service.
//   - No hot restart. SIGUSR2 makes Serve fork a new process, which does not
//     fit a Go-Spring container.
//   - Two log systems. tRPC-Go's own logger and Go-Spring's are separate; the
//     output of both appears on the console.
//   - Two signal paths. Serve installs tRPC-Go's own OS signal handlers
//     beside Go-Spring's; a direct SIGTERM is caught by both, and whichever
//     fires first tears the server down.
package StarterTRPC

import (
	"context"

	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/errutil"
	"go.uber.org/automaxprocs/maxprocs"
	trpc "trpc.group/trpc-go/trpc-go"
	trpclog "trpc.group/trpc-go/trpc-go/log"
	"trpc.group/trpc-go/trpc-go/server"
)

// serverTag tags this starter's server logs.
var serverTag = log.RegisterAppTag("trpc", "server")

// Server is the bean that assembles a tRPC [Instance]. The process requires
// exactly one, named "trpc"; its presence is what makes the process a server.
// [NewInstance] is the standard assembly a Server bean builds on.
//
// The name a Server receives is OPAQUE: it identifies the family and is good
// for logs and labels only. Per-process differences belong in [Config] and in
// the trpc_go.yaml it names.
type Server interface {
	Build(ctx context.Context, name string, config Config, runtime *inbound.Runtime) (*Instance, error)
}

// Instance is what a tRPC server serves with: the native server, embedded, so
// services are registered on it exactly as on what trpc.NewServer returns.
type Instance struct {
	*server.Server
}

// NewInstance builds the standard [Instance] from the global Config the
// starter's module published and returns it ready to serve, no service
// registered. Server options override the file, as they do upstream.
//
// It differs from trpc.NewServer in how it fails: where that panics on a
// filter named but never imported, this returns the error, so the server
// bean fails at construction instead of the process crashing.
func NewInstance(opt ...server.Option) (instance *Instance, err error) {
	// trpc.NewServerWithConfig panics on a filter named in the file but never
	// imported: that panic is the construction error.
	defer func() {
		if p := recover(); p != nil {
			instance, err = nil, errutil.Explain(nil, "%v", p)
		}
	}()
	svr := trpc.NewServerWithConfig(trpc.GlobalConfig(), opt...)
	return &Instance{Server: svr}, nil
}

// ServerStarter adapts a tRPC [Instance] to the Go-Spring server lifecycle.
type ServerStarter struct {
	name     string
	conf     string
	instance *Instance
	done     chan struct{}
}

// NewServerStarter wraps a tRPC [Instance] for the Go-Spring lifecycle.
func NewServerStarter(name string, conf string, instance *Instance) *ServerStarter {
	return &ServerStarter{name: name, conf: conf, instance: instance, done: make(chan struct{})}
}

var _ gs.Server = (*ServerStarter)(nil)

// Run starts serving once Go-Spring signals readiness. Serve blocks
// internally, so it runs in a goroutine while Run parks until the server
// exits or Stop is called.
func (s *ServerStarter) Run(ctx context.Context, sig gs.ReadySignal) error {
	<-sig.TriggerAndWait()

	log.Info(ctx, serverTag, "trpc server starting",
		log.String("name", s.name), log.String("conf", s.conf))
	errCh := make(chan error, 1)
	go func() {
		// Serve binds the listener and blocks until Close/ a signal.
		errCh <- s.instance.Serve()
	}()

	select {
	case err := <-errCh:
		if err != nil {
			log.Error(ctx, serverTag, err, "trpc server failed",
				log.String("name", s.name), log.String("conf", s.conf))
			return errutil.Explain(err, "trpc: serve server %q", s.name)
		}
		return nil
	case <-s.done:
		return nil
	}
}

// Stop closes the tRPC server, which closes the plugins the file set up and
// unblocks Serve, then signals Run to return so Go-Spring can complete
// shutdown. tRPC's Close takes no context and returns no error worth acting
// on, so ctx only tags the shutdown log.
func (s *ServerStarter) Stop(ctx context.Context) error {
	log.Info(ctx, serverTag, "trpc server shutting down",
		log.String("name", s.name), log.String("conf", s.conf))
	_ = s.instance.Close(nil)
	close(s.done)
	return nil
}

// loadFramework runs the startup sequence of trpc.NewServer up to the server:
// load the file, publish it as the global Config, set plugins up, register
// the client backends and size GOMAXPROCS to the container. It returns the
// function that closes the plugins, which the caller arranges to run when the
// process is done. It is run once per process, by the starter's module.
func loadFramework(c Config) (func() error, error) {
	cfg, err := trpc.LoadConfig(c.Conf)
	if err != nil {
		return nil, errutil.Explain(err, "trpc: load %s", c.Conf)
	}
	trpc.SetGlobalConfig(cfg)

	closePlugins, err := trpc.SetupPlugins(cfg.Plugins)
	if err != nil {
		return nil, errutil.Explain(err, "trpc: setup the plugins of %s", c.Conf)
	}
	if err := trpc.SetupClients(&cfg.Client); err != nil {
		_ = closePlugins()
		return nil, errutil.Explain(err, "trpc: setup the clients of %s", c.Conf)
	}
	_, _ = maxprocs.Set(maxprocs.Logger(trpclog.Debugf))
	return closePlugins, nil
}
