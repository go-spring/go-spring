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
	// Component declares what this starter contributes: one Kitex server under
	// the spring.kitex family prefix. Kitex holds one Server per process, so
	// there is no instance level: the several services of a process are
	// registered on that one server.
	starter.Component("kitex",
		starter.Kind("kitex"),
		starter.Claims("${spring.kitex}", ""),
		starter.Config[Config](),
	)

	// One gs.Server bean under "${spring.kitex}", built by the [Server] bean
	// named "kitex" and exported so the application never wires the server
	// lifecycle itself. A process with no kitex configuration registers no
	// beans.
	gs.Module(gs.OnProperty("spring.kitex"), func(ctx context.Context, r gs.BeanProvider, p flatten.Storage) error {
		var c Config
		if err := conf.Bind(p, &c, "${spring.kitex}"); err != nil {
			return err
		}
		r.Provide(newServer, gs.IndexArg(0, gs.ContextArg()), gs.IndexArg(1, gs.ValueArg(c)), gs.IndexArg(2, gs.TagArg("kitex"))).
			Name("kitex")
		return nil
	})
}

// newServer builds the gs.Server through the [Server] bean named "kitex".
func newServer(ctx context.Context, c Config, server Server, runtime *inbound.Runtime) (gs.Server, error) {
	instance, err := server.Build(ctx, "kitex", c, runtime)
	if err != nil {
		log.Error(ctx, log.TagAppDef, err, "kitex create server failed")
		return nil, errutil.Explain(err, "kitex: create server")
	}
	if instance == nil {
		return nil, errutil.Explain(nil, "kitex: server bean returned a nil instance")
	}
	return NewServerStarter("kitex", instance), nil
}
