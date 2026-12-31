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

// Package StarterGoZeroREST runs one go-zero REST server as a Go-Spring starter
// bean, following go-zero's own model: a native RestConf and one server per
// process. The "${spring.go-zero-rest}" block becomes one [ServerStarter]
// bean, named "go-zero-rest" and exported as a gs.Server.
//
// # Configuration
//
// The starter binds the endpoint and points at a native go-zero config file:
//
//	spring.go-zero-rest.addr=127.0.0.1:8888
//	spring.go-zero-rest.config-file=etc/api.yaml
//
// [Config] carries the listen address, an optional service name and the native
// config file. The file is loaded with go-zero's own conf.Load, so its key
// names, embedded ServiceConf fields and `json:"default=..."` values behave
// exactly as go-zero documents them. It is the one path for every RestConf
// field: TLS, timeouts, max connections/bytes, the built-in middleware
// switches, the tracing and metrics agents. There is no second, code-level
// mirror of those fields.
//
// Addr always owns the endpoint: the file's Host and Port are replaced. Name
// overrides the file's Name; when neither is set the service is called
// "go-zero". Without a file, go-zero's defaults still apply, because conf.Load
// and the starter's no-file path both start from the same defaults.
//
// The process requires exactly one [Server] bean, named "go-zero-rest", and a
// process with no Server bean fails construction. There is no selection key.
// The bundled [NewInstance] is the standard assembly — the native RestConf,
// nothing mounted — and it is not registered as a bean. The application's
// Server bean calls it and mounts its routes on what comes back:
//
//	type apiServer struct{ ctrl *Controller }
//
//	func (s *apiServer) Build(ctx context.Context, name string, config Config, runtime *inbound.Runtime) (*Instance, error) {
//		instance, err := NewInstance(config, nil)
//		if err != nil {
//			return nil, err
//		}
//		routes(instance.REST, s.ctrl)
//		return instance, nil
//	}
//
//	gs.Provide(func(ctrl *Controller) Server { return &apiServer{ctrl} }).Name("go-zero-rest")
//
// The starter wraps the returned [Instance] as the [ServerStarter], which owns
// the lifecycle.
//
// # Building the server
//
// [Server] is the one code seam, and it owns the full assembly. Routes,
// middleware ([rest.Server].Use) and the native rest.RunOptions live in the
// Server bean. A Server bean that needs rest.RunOptions — custom 404/405
// handlers, CORS, file or metrics routes — passes them to [NewInstance], and
// RestConf fields are not options: they belong to the native config file.
//
// NewInstance takes the process-wide *service.ServiceConf as its second
// argument and applies it on top of the file's. A Server bean that wants it
// injects it itself as an optional bean, which is nil when the process sets
// no spring.go-zero.config-file:
//
//	gs.Provide(func(shared *service.ServiceConf) Server { return &apiServer{shared} }, gs.TagArg("?")).Name("go-zero-rest")
//
// A bare gs.TagArg("?") binds to the first parameter; when the constructor has
// other parameters before shared, mark its position with gs.IndexArg:
//
//	gs.Provide(func(g *Greeter, shared *service.ServiceConf) Server { ... },
//		gs.IndexArg(1, gs.TagArg("?"))).Name("go-zero-rest")
//
// Never branch on the name a Server bean is handed; per-process differences
// belong in [Config] and in the config file it names.
package StarterGoZeroREST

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
	// go-zero rest holds one server per process, so the key has no instance
	// name.
	starter.Component("go-zero-rest",
		starter.Kind("go-zero-rest"),
		starter.Claims("${spring.go-zero-rest}", ""),
		starter.Config[Config](),
	)

	// One gs.Server bean under "${spring.go-zero-rest}", built by the [Server]
	// bean named "go-zero-rest". A process with no go-zero-rest configuration
	// registers no beans.
	gs.Module(gs.OnProperty("spring.go-zero-rest"), func(ctx context.Context, r gs.BeanProvider, p flatten.Storage) error {
		var c Config
		if err := conf.Bind(p, &c, "${spring.go-zero-rest}"); err != nil {
			return err
		}
		r.Provide(newServer, gs.IndexArg(0, gs.ContextArg()),
			gs.IndexArg(1, gs.ValueArg(c)),
			gs.IndexArg(2, gs.TagArg("go-zero-rest")),
		).Name("go-zero-rest")
		return nil
	})
}

// newServer builds the gs.Server through the [Server] bean named
// "go-zero-rest".
func newServer(ctx context.Context, c Config, server Server, runtime *inbound.Runtime) (gs.Server, error) {
	instance, err := server.Build(ctx, "go-zero-rest", c, runtime)
	if err != nil {
		log.Error(ctx, log.TagAppDef, err, "go-zero rest create server failed")
		return nil, errutil.Explain(err, "go-zero rest: create server")
	}
	if instance == nil {
		return nil, errutil.Explain(nil, "go-zero rest: server bean returned a nil instance")
	}
	return NewServerStarter("go-zero-rest", instance), nil
}
