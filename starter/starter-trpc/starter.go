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
	"go-spring.org/log"
	"go-spring.org/spring/conf"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/starter"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/flatten"
)

func init() {
	// Component declares what this starter contributes: one server under the
	// trpc family prefix.
	starter.Component("trpc",
		starter.Kind("trpc"),
		starter.Claims("${spring.trpc}", ""),
		starter.Config[Config](),
	)

	// The bundled driver is a DEFAULT bean, not a nil fallback: it is registered
	// unconditionally, so the ctor below can require one — under gs the Driver is
	// never nil. Which Driver the server uses is the config's call: an
	// application that contributes its own names it in spring.trpc.driver;
	// nothing is displaced implicitly.
	gs.Provide(func() Driver { return DefaultDriver{} }).Name("trpc.driver")

	// One gs.Server bean under "${spring.trpc}", exported so the application
	// never wires the server lifecycle itself, and only when the application
	// names a Driver (spring.trpc.driver): naming one is what makes this
	// process a server. There is no instance level: tRPC-Go holds one framework
	// Config per process, and the several services of a process are entries in
	// that one trpc_go.yaml. A gs.Module binds the flat Config so the Driver
	// can be selected by the key's value.
	gs.Module(gs.OnProperty("spring.trpc"), func(r gs.BeanProvider, p flatten.Storage) error {
		var c Config
		if err := conf.Bind(p, &c, "${spring.trpc}"); err != nil {
			return err
		}
		r.Provide(newServer, gs.IndexArg(1, gs.ValueArg(c)), gs.IndexArg(2, gs.TagArg(c.Driver))).
			Condition(gs.OnProperty("spring.trpc.driver")).
			Name("trpc").
			As[gs.Server]()
		return nil
	})

	// A process that serves nothing still gets its framework file loaded —
	// plugins, client backends — when it contributes a [SetupFunc]. The two
	// never both apply: a process that names a driver serves, and its server
	// loads the file already.
	gs.Provide(NewFramework, gs.TagArg("${spring.trpc}")).
		Condition(gs.OnBean[SetupFunc](), gs.Not(gs.OnProperty("spring.trpc.driver"))).
		Name("trpcFramework").
		As[gs.Rooter]()
}

// newServer is the gs entry: it dispatches to the injected Driver — the
// required assembly Driver bean, which the container always supplies (the
// bundled DefaultDriver is registered unconditionally) — and the driver owns
// the full assembly, services included. See the Driver interface doc.
func newServer(ctx *gs.ContextProvider, c Config, d Driver) (*Server, error) {
	log.Debug(ctx.Context, log.TagAppDef, "creating trpc server", func() []log.Field {
		return []log.Field{
			log.String("conf", c.Conf),
			log.String("driver", c.Driver),
		}
	})

	s, err := d.CreateServer(ctx.Context, "trpc", c)
	if err != nil {
		log.Error(ctx.Context, log.TagAppDef, err, "trpc create server failed")
		return nil, errutil.Explain(err, "failed to create trpc server")
	}
	if s == nil {
		return nil, errutil.Explain(nil, "trpc driver returned a nil server")
	}
	log.Info(ctx.Context, log.TagAppDef, "create trpc server success", log.String("conf", c.Conf))
	return s, nil
}
