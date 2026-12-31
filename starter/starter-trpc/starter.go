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
	"go-spring.org/spring/conf"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/starter"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/flatten"
)

func init() {
	starter.Component("trpc",
		starter.Kind("trpc"),
		starter.Claims("${spring.trpc}", ""),
		starter.Config[Config](),
	)

	// The framework file is loaded here, once, for every process that
	// configures "${spring.trpc}": the global Config published, the plugins
	// set up, the client backends registered. A process that serves builds
	// its server on that; one that only calls needs nothing more.
	//
	// One gs.Server bean follows, exported so the application never wires the
	// server lifecycle itself, and only when the application provides a
	// [Server] bean: providing one is what makes this process a server. There
	// is no instance level: tRPC-Go holds one framework Config per process,
	// and the several services of a process are entries in that one
	// trpc_go.yaml.
	gs.Module(gs.OnProperty("spring.trpc"), func(ctx context.Context, r gs.BeanProvider, p flatten.Storage) error {
		var c Config
		if err := conf.Bind(p, &c, "${spring.trpc}"); err != nil {
			return err
		}

		closePlugins, err := loadFramework(c)
		if err != nil {
			return err
		}
		gs.RegisterStopper("trpc-plugins", func(context.Context) error {
			return closePlugins()
		})

		r.Provide(newServer, gs.IndexArg(0, gs.ContextArg()),
			gs.IndexArg(1, gs.ValueArg(c)),
			gs.IndexArg(2, gs.TagArg("trpc")),
		).Condition(gs.OnBean[Server]()).Name("trpc")
		return nil
	})
}

// newServer builds the gs.Server through the [Server] bean named "trpc".
func newServer(ctx context.Context, config Config, server Server, runtime *inbound.Runtime) (gs.Server, error) {
	instance, err := server.Build(ctx, "trpc", config, runtime)
	if err != nil {
		log.Error(ctx, log.TagAppDef, err, "trpc create server failed")
		return nil, errutil.Explain(err, "trpc: create server")
	}
	if instance == nil {
		return nil, errutil.Explain(nil, "trpc: server bean returned a nil instance")
	}
	return NewServerStarter("trpc", config.Conf, instance), nil
}
