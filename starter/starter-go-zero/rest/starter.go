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

package StarterGoZeroREST

import (
	"github.com/zeromicro/go-zero/rest"
	"go-spring.org/spring/conf"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/starter"
	"go-spring.org/stdlib/flatten"
)

func init() {
	// Component declares what this starter contributes: one server under the
	// go-zero-rest family prefix. go-zero rest holds one server per process, so
	// the key has no instance name.
	starter.Component("go-zero-rest",
		starter.Kind("go-zero-rest"),
		starter.Claims("${spring.go-zero-rest}", ""),
		starter.Config[Config](),
	)

	// The optional native run-options extension point: a no-op default that an
	// application bean of the same type replaces. RestConf fields live in the
	// native config file instead.
	gs.Provide(func() OptionsFunc {
		return func(Config) ([]rest.RunOption, error) { return nil, nil }
	}).Condition(gs.OnMissingBean[OptionsFunc]()).Caller(1)

	// One gs.Server bean under "${spring.go-zero-rest}", exported so the
	// application never wires the server lifecycle itself. The RegisterFunc is
	// required: a configured server without one fails at dependency resolution
	// instead of silently serving nothing. A process with no go-zero-rest
	// configuration registers no beans.
	gs.Module(gs.OnProperty("spring.go-zero-rest"), func(r gs.BeanProvider, p flatten.Storage) error {
		// The entry is bound here so its ${register-func} key can select the
		// bean by name. The constructor binds the same prefix again for its
		// Config argument; an empty key falls back to the single bean by type.
		var c Config
		if err := conf.Bind(p, &c, "${spring.go-zero-rest}"); err != nil {
			return err
		}
		r.Provide(newServer,
			gs.IndexArg(0, gs.TagArg("${spring.go-zero-rest}")),
			gs.IndexArg(2, gs.TagArg(c.RegisterFunc)),
		).Name("go-zero-rest").
			As[gs.Server]()
		return nil
	})
}
