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

package StarterGoFrameGRPC

import (
	"go-spring.org/spring/conf"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/starter"
	"go-spring.org/stdlib/flatten"
)

func init() {
	// Component declares what this starter contributes: one server instance per
	// entry under the goframe-grpc family prefix.
	starter.Component("goframe-grpc",
		starter.Kind("goframe-grpc"),
		starter.Claims("${spring.goframe-grpc}", ""),
		starter.Config[Config](),
	)
	// The bundled driver is a DEFAULT bean, not a nil fallback: it is registered
	// unconditionally, so the ctor below can require one — under gs the Driver is
	// never nil. Which Driver an instance uses is the config's call: an application
	// that contributes its own names it in the entry's ${driver} key; nothing is
	// displaced implicitly.
	gs.Provide(func() Driver { return DefaultDriver{} }).Caller(1)

	// One gs.Server bean per entry under "${spring.goframe-grpc}", named
	// "<family>.<name>" (a process runs many server families, and the bare
	// instance name would collide across them), exported so the
	// application never wires the server lifecycle itself.
	gs.Module(gs.OnProperty("spring.goframe-grpc"), func(r gs.BeanProvider, p flatten.Storage) error {
		return conf.BindEach(p, "${spring.goframe-grpc}", func(name string, c Config) error {
			// This ctor is the gs entry: it dispatches to the injected Driver, which owns
			// the whole assembly, services included. The Driver param (index 3) is selected
			// by the entry's ${driver} key: unset → the single Driver bean (an error when
			// more than one is registered — then name the one to use); set → that bean
			// name, and naming a bean that does not exist fails loud.
			r.Provide(newServer,
				gs.IndexArg(1, gs.ValueArg(name)),
				gs.IndexArg(2, gs.ValueArg(c)),
				gs.IndexArg(3, gs.TagArg(c.Driver)),
			).Name("goframe-grpc." + name).As[gs.Server]().Caller(1)
			return nil
		})
	})
}

// newServer is the gs entry: it hands the instance's name and bound Config to
// the injected Driver and returns the Server that driver assembled, complete.
// See the Driver interface doc for the assembly contract and the two
// customization shapes.
func newServer(ctx *gs.ContextProvider, name string, c Config, d Driver) (*Server, error) {
	return d.CreateServer(ctx.Context, name, c)
}
