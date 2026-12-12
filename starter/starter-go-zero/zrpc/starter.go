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
	"github.com/zeromicro/go-zero/zrpc"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/starter"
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

	// The optional extension point: a no-op default that an application bean of
	// the same type replaces.
	gs.Provide(func() OptionsFunc {
		return func(Config, *zrpc.RpcServerConf) ([]grpc.ServerOption, error) { return nil, nil }
	}).Condition(gs.OnMissingBean[OptionsFunc]()).Caller(1)

	// One gs.Server bean under "${spring.go-zero-zrpc}", exported so the
	// application never wires the server lifecycle itself, and only when the
	// application contributes a [RegisterFunc]: without one there is nothing to
	// serve.
	gs.Provide(NewServer, gs.TagArg("${spring.go-zero-zrpc}")).
		Condition(gs.OnBean[RegisterFunc]()).
		Name("go-zero-zrpc").
		As[gs.Server]()
}
