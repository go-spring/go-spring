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

	// One gs.Server bean under "${spring.trpc}", exported so the application
	// never wires the server lifecycle itself, and only when the application
	// provides a [Server] bean: providing one is what makes this process a
	// server. There is no instance level: tRPC-Go holds one framework Config
	// per process, and the several services of a process are entries in that
	// one trpc_go.yaml. A gs.Module binds the flat Config.
	gs.Module(gs.OnProperty("spring.trpc"), func(r gs.BeanProvider, p flatten.Storage) error {
		var c Config
		if err := conf.Bind(p, &c, "${spring.trpc}"); err != nil {
			return err
		}
		r.Provide(newServer, gs.IndexArg(1, gs.ValueArg(c)), gs.IndexArg(2, gs.TagArg("trpc"))).
			Condition(gs.OnBean[Server]()).
			Name("trpc")
		return nil
	})

	// A process that serves nothing still gets its framework file loaded —
	// plugins, client backends — when it contributes a [SetupFunc]. The two
	// never both apply: a process that provides a Server bean serves, and its
	// server loads the file already.
	gs.Provide(NewFramework, gs.TagArg("${spring.trpc}")).
		Condition(gs.OnBean[SetupFunc](), gs.Not(gs.OnBean[Server]())).
		Name("trpcFramework").
		As[gs.Rooter]()
}

// newServer builds the gs.Server through the [Server] bean named "trpc".
func newServer(ctx *gs.ContextProvider, config Config, server Server, runtime *inbound.Runtime) (gs.Server, error) {
	instance, err := server.Build(ctx.Context, "trpc", config, runtime)
	if err != nil {
		log.Error(ctx.Context, log.TagAppDef, err, "trpc create server failed")
		return nil, errutil.Explain(err, "trpc: create server")
	}
	if instance == nil {
		return nil, errutil.Explain(nil, "trpc: server bean returned a nil instance")
	}
	return NewServerStarter("trpc", config.Conf, instance), nil
}
