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
	// go-zero zrpc holds one server per process, so the key has no instance
	// name.
	starter.Component("go-zero-zrpc",
		starter.Kind("go-zero-zrpc"),
		starter.Claims("${spring.go-zero-zrpc}", ""),
		starter.Config[Config](),
	)

	// One gs.Server bean under "${spring.go-zero-zrpc}", built by the [Server]
	// bean named "go-zero-zrpc". A process with no go-zero-zrpc configuration
	// registers no beans.
	gs.Module(gs.OnProperty("spring.go-zero-zrpc"), func(ctx context.Context, r gs.BeanProvider, p flatten.Storage) error {
		var c Config
		if err := conf.Bind(p, &c, "${spring.go-zero-zrpc}"); err != nil {
			return err
		}
		r.Provide(newServer, gs.IndexArg(0, gs.ContextArg()),
			gs.IndexArg(1, gs.ValueArg(c)),
			gs.IndexArg(2, gs.TagArg("go-zero-zrpc")),
		).Name("go-zero-zrpc")
		return nil
	})
}

// newServer builds the gs.Server through the [Server] bean named
// "go-zero-zrpc".
func newServer(ctx context.Context, c Config, server Server, runtime *inbound.Runtime) (gs.Server, error) {
	instance, err := server.Build(ctx, "go-zero-zrpc", c, runtime)
	if err != nil {
		log.Error(ctx, log.TagAppDef, err, "go-zero zrpc create server failed")
		return nil, errutil.Explain(err, "go-zero zrpc: create server")
	}
	if instance == nil {
		return nil, errutil.Explain(nil, "go-zero zrpc: server bean returned a nil instance")
	}
	return NewServerStarter("go-zero-zrpc", instance), nil
}
