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

package StarterGoZeroZRPC

import (
	"github.com/zeromicro/go-zero/core/service"
	"go-spring.org/log"
	"go-spring.org/spring/conf"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/starter"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/flatten"
)

func init() {
	// Component declares what this starter contributes: one server under the
	// go-zero-zrpc family prefix. zrpc holds one server per process, so the key
	// has no instance name.
	starter.Component("go-zero-zrpc",
		starter.Kind("go-zero-zrpc"),
		starter.Claims("${spring.go-zero-zrpc}", ""),
		starter.Config[Config](),
	)

	// The bundled driver is a DEFAULT bean, not a nil fallback: it is registered
	// unconditionally, so the ctor below can require one — under gs the Driver is
	// never nil. It carries the process-wide *service.ServiceConf when the
	// application provides one (optional injection). Which Driver the server
	// uses is the config's call: an application that contributes its own names
	// it in spring.go-zero-zrpc.driver; nothing is displaced implicitly.
	gs.Provide(func(shared *service.ServiceConf) Driver { return DefaultDriver{Shared: shared} },
		gs.TagArg("?")).Name("go-zero-zrpc.driver")

	// One gs.Server bean under "${spring.go-zero-zrpc}", exported so the
	// application never wires the server lifecycle itself. A process with no
	// go-zero-zrpc configuration registers no beans. A gs.Module binds the flat
	// Config so the Driver can be selected by the key's value.
	gs.Module(gs.OnProperty("spring.go-zero-zrpc"), func(r gs.BeanProvider, p flatten.Storage) error {
		var c Config
		if err := conf.Bind(p, &c, "${spring.go-zero-zrpc}"); err != nil {
			return err
		}
		r.Provide(newServer, gs.IndexArg(1, gs.ValueArg(c)), gs.IndexArg(2, gs.TagArg(c.Driver))).
			Name("go-zero-zrpc").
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
	log.Debug(ctx.Context, log.TagAppDef, "creating go-zero zrpc server", func() []log.Field {
		return []log.Field{
			log.String("addr", c.Addr),
			log.String("driver", c.Driver),
		}
	})

	s, err := d.CreateServer(ctx.Context, "go-zero-zrpc", c)
	if err != nil {
		log.Error(ctx.Context, log.TagAppDef, err, "go-zero zrpc create server failed")
		return nil, errutil.Explain(err, "failed to create go-zero zrpc server")
	}
	if s == nil {
		return nil, errutil.Explain(nil, "go-zero zrpc driver returned a nil server")
	}
	log.Info(ctx.Context, log.TagAppDef, "create go-zero zrpc server success", log.String("addr", c.Addr))
	return s, nil
}
