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

package StarterGRPCServer

import (
	"go-spring.org/spring/conf"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/starter"
	"go-spring.org/stdlib/flatten"
	"google.golang.org/grpc"
)

func init() {
	// Component declares what this starter contributes: one server instance per
	// entry under the grpc family prefix.
	starter.Component("grpc-server",
		starter.Kind("grpc"),
		starter.Claims("${spring.grpc}", ""),
		starter.Config[Config](),
	)
	// The optional construction seam: a no-op default that an application bean
	// of the same type replaces (unary/stream interceptors, other options).
	gs.Provide(func() OptionsFunc {
		return func(Config) ([]grpc.ServerOption, error) { return nil, nil }
	}).Condition(gs.OnMissingBean[OptionsFunc]()).Caller(1)

	// One gs.Server bean per entry under "${spring.grpc}", named
	// "<family>.<name>" (a process runs many server families, and the bare
	// instance name would collide across them), exported so the
	// application never wires the server lifecycle itself. A server bean exists
	// only when the application contributes a [RegisterFunc]: without one there
	// is nothing to serve.
	gs.Module(gs.OnProperty("spring.grpc"), func(r gs.BeanProvider, p flatten.Storage) error {
		return conf.BindEach(p, "${spring.grpc}", func(name string, c Config) error {
			// The RegisterFunc (index 2) is selected by this entry's
			// ${register-func} key: unset → the single RegisterFunc bean (an error
			// when more than one is registered — then name the one to use); set →
			// that bean name, and naming a bean that does not exist fails loud.
			r.Provide(NewServer,
				gs.IndexArg(0, gs.ValueArg(name)),
				gs.IndexArg(1, gs.ValueArg(c)),
				gs.IndexArg(3, gs.TagArg(c.RegisterFunc)),
			).Condition(gs.OnBean[RegisterFunc]()).Name("grpc." + name).As[gs.Server]().Caller(1)
			return nil
		})
	})
}
