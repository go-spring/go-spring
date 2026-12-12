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
	"github.com/cloudwego/kitex/server"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/starter"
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

	// The optional native options extension point. The default adds nothing;
	// an application that provides its own OptionsFunc bean replaces it
	// (OnMissingBean), which is how TLS, registry, tracing and middleware ride
	// on the native server.
	gs.Provide(func() OptionsFunc {
		return func(Config) ([]server.Option, error) { return nil, nil }
	}).Condition(gs.OnMissingBean[OptionsFunc]()).Caller(1)

	// One gs.Server bean under "${spring.kitex}", exported so the application
	// never wires the server lifecycle itself, and only when the application
	// contributes a [RegisterFunc]: without one there is nothing to serve. The
	// Config is bound at index 0; the [OptionsFunc] and [RegisterFunc] are
	// autowired at indices 1 and 2.
	gs.Provide(NewServer, gs.TagArg("${spring.kitex}")).
		Condition(gs.OnBean[RegisterFunc]()).
		Name("kitex").
		As[gs.Server]()
}
