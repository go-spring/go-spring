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

package StarterTRPC

import (
	"go-spring.org/spring/gs"
	"go-spring.org/spring/starter"
)

func init() {
	// Component declares what this starter contributes: one server under the
	// trpc family prefix.
	starter.Component("trpc",
		starter.Kind("trpc"),
		starter.Claims("${spring.trpc}", ""),
		starter.Config[Config](),
	)

	// One gs.Server bean under "${spring.trpc}", exported so the application
	// never wires the server lifecycle itself, and only when the application
	// contributes a [RegisterFunc]: without one there is nothing to serve.
	// The Config is bound at index 0 and the [RegisterFunc] is autowired
	// at index 1. There is no instance level: tRPC-Go holds one framework
	// Config per process, and the several services of a process are entries in
	// that one trpc_go.yaml.
	gs.Provide(NewServer, gs.TagArg("${spring.trpc}")).
		Name("trpc").
		Condition(gs.OnBean[RegisterFunc]()).
		As[gs.Server]()

	// A process that serves nothing still gets its framework file loaded —
	// plugins, client backends — when it contributes a [SetupFunc]. The
	// server loads the file already, so the two never both apply.
	gs.Provide(NewFramework, gs.TagArg("${spring.trpc}")).
		Condition(gs.OnBean[SetupFunc](), gs.Not(gs.OnBean[RegisterFunc]())).
		Name("trpcFramework").
		As[gs.Rooter]()
}
