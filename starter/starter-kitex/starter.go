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
	"go-spring.org/log"
	"go-spring.org/spring/conf"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/starter"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/flatten"
)

func init() {
	// Component declares what this starter contributes: one Kitex server under
	// the spring.kitex family prefix. Kitex holds one Server per process, so
	// like tRPC there is no instance level: the several services of a process
	// are registered on that one server.
	starter.Component("kitex",
		starter.Kind("kitex"),
		starter.Claims("${spring.kitex}", ""),
		starter.Config[Config](),
	)

	// The bundled driver is a DEFAULT bean, not a nil fallback: it is registered
	// unconditionally, so the ctor below can require one — under gs the Driver is
	// never nil. Which Driver the server uses is the config's call: an
	// application that contributes its own names it in spring.kitex.driver;
	// nothing is displaced implicitly.
	gs.Provide(func() Driver { return DefaultDriver{} }).Name("kitex.driver")

	// One gs.Server bean under "${spring.kitex}", exported so the application
	// never wires the server lifecycle itself. A process with no kitex
	// configuration registers no beans. A gs.Module binds the flat Config so
	// the Driver can be selected by the key's value.
	gs.Module(gs.OnProperty("spring.kitex"), func(r gs.BeanProvider, p flatten.Storage) error {
		var c Config
		if err := conf.Bind(p, &c, "${spring.kitex}"); err != nil {
			return err
		}
		r.Provide(newServer, gs.IndexArg(1, gs.ValueArg(c)), gs.IndexArg(2, gs.TagArg(c.Driver))).
			Name("kitex").
			As[gs.Server]()
		return nil
	})
}

// newServer is the gs entry: it dispatches to the injected Driver — the
// required assembly Driver bean, which the container always supplies (the
// bundled DefaultDriver is registered unconditionally) — and the driver owns
// the full assembly, services and native options included. See the Driver
// interface doc.
func newServer(ctx *gs.ContextProvider, c Config, d Driver) (*Server, error) {
	log.Debug(ctx.Context, log.TagAppDef, "creating kitex server", func() []log.Field {
		return []log.Field{
			log.String("addr", c.Addr),
			log.String("name", c.Name),
			log.String("driver", c.Driver),
		}
	})

	s, err := d.CreateServer(ctx.Context, "kitex", c)
	if err != nil {
		log.Error(ctx.Context, log.TagAppDef, err, "kitex create server failed")
		return nil, errutil.Explain(err, "failed to create kitex server")
	}
	if s == nil {
		return nil, errutil.Explain(nil, "kitex driver returned a nil server")
	}
	log.Info(ctx.Context, log.TagAppDef, "create kitex server success", log.String("addr", c.Addr))
	return s, nil
}
