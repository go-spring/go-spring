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

package StarterHertz

import (
	"go-spring.org/log"
	"go-spring.org/spring/conf"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/starter"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/flatten"
)

func init() {
	// Component declares what this starter contributes: one server instance per
	// entry under the hertz family prefix.
	starter.Component("hertz",
		starter.Kind("hertz"),
		starter.Claims("${spring.hertz}", ""),
		starter.Config[Config](),
	)

	// The bundled driver is a DEFAULT bean, not a nil fallback: it is registered
	// unconditionally, so the ctor below can require one — under gs the Driver is
	// never nil. Which Driver an instance uses is the config's call: an
	// application that contributes its own names it in the entry's ${driver}
	// key; nothing is displaced implicitly.
	gs.Provide(func() Driver { return DefaultDriver{} }).Name("hertz.driver")

	// One gs.Server bean per entry under "${spring.hertz}", named after that
	// entry and exported so the application never wires the server lifecycle
	// itself. The prefix names the implementation, so no `backend`
	// discriminator is needed: every key is an instance except the family-level
	// `default-driver`, which is hidden from the binder through a Storage view
	// and reaches the entries as the `driver` tag's default. A process with no
	// hertz configuration at all registers no beans.
	gs.Module(gs.OnProperty("spring.hertz"), func(r gs.BeanProvider, p flatten.Storage) error {
		// `${spring.hertz:=}`: a baseline that sets default-driver for every app
		// must not fail the apps that have no hertz entry at all.
		p = flatten.WithoutMapKeys(p, "spring.hertz", []string{"default-driver"})
		return conf.BindEach(p, "${spring.hertz:=}", func(name string, c Config) error {
			// The Driver param (index 3) is selected by the entry's ${driver}
			// key: unset → the single Driver bean (an error when more than one
			// is registered — then name the one to use); set → that bean name,
			// and naming a bean that does not exist fails loud.
			r.Provide(newServer,
				gs.IndexArg(1, gs.ValueArg(name)),
				gs.IndexArg(2, gs.ValueArg(c)),
				gs.IndexArg(3, gs.TagArg(c.Driver)),
			).Name(name).As[gs.Server]()
			return nil
		})
	})
}

// newServer is the gs entry: it dispatches to the injected Driver — the
// required assembly Driver bean, which the container always supplies (the
// bundled DefaultDriver is registered unconditionally) — and the driver owns
// the full assembly, routes included. The Driver returns the Server complete,
// so nothing runs after this returns. See the Driver interface doc for the
// assembly contract and the two customization shapes.
func newServer(ctx *gs.ContextProvider, name string, c Config, d Driver) (*Server, error) {
	log.Debug(ctx.Context, log.TagAppDef, "creating hertz server", func() []log.Field {
		return []log.Field{
			log.String("name", name),
			log.String("addr", c.Addr),
			log.String("driver", c.Driver),
		}
	})

	s, err := d.CreateServer(ctx.Context, name, c)
	if err != nil {
		log.Error(ctx.Context, log.TagAppDef, err, "hertz create server failed")
		return nil, errutil.Explain(err, "failed to create hertz server")
	}
	if s == nil {
		return nil, errutil.Explain(nil, "hertz driver returned a nil server")
	}
	log.Info(ctx.Context, log.TagAppDef, "create hertz server success", log.String("addr", c.Addr))
	return s, nil
}
