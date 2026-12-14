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
	"go-spring.org/spring/conf"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/starter"
	"go-spring.org/stdlib/flatten"
	"google.golang.org/grpc"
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

	// The optional native gRPC options extension point: a no-op default that an
	// application bean of the same type replaces. RpcServerConf fields live in
	// the native config file instead.
	gs.Provide(func() OptionsFunc {
		return func(Config) ([]grpc.ServerOption, error) { return nil, nil }
	}).Condition(gs.OnMissingBean[OptionsFunc]()).Caller(1)

	// One gs.Server bean under "${spring.go-zero-zrpc}", exported so the
	// application never wires the server lifecycle itself. The RegisterFunc is
	// required: a configured server without one fails at dependency resolution
	// instead of silently serving nothing. A process with no go-zero-zrpc
	// configuration registers no beans.
	gs.Module(gs.OnProperty("spring.go-zero-zrpc"), func(r gs.BeanProvider, p flatten.Storage) error {
		// The entry is bound here so its ${register-func} key can select the
		// bean by name. The constructor binds the same prefix again for its
		// Config argument; an empty key falls back to the single bean by type.
		var c Config
		if err := conf.Bind(p, &c, "${spring.go-zero-zrpc}"); err != nil {
			return err
		}
		r.Provide(newServer,
			gs.IndexArg(0, gs.TagArg("${spring.go-zero-zrpc}")),
			gs.IndexArg(2, gs.TagArg(c.RegisterFunc)),
		).Name("go-zero-zrpc").
			As[gs.Server]()
		return nil
	})
}
