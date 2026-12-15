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

	// One gs.Server bean under "${spring.kitex}", exported so the application
	// never wires the server lifecycle itself. The RegisterFunc is required: a
	// configured server without one fails at dependency resolution instead of
	// silently serving nothing. A process with no kitex configuration registers
	// no beans.
	gs.Provide(NewServer,
		gs.IndexArg(0, gs.TagArg("${spring.kitex}")),
		gs.IndexArg(1, gs.TagArg("?")),
	).Condition(gs.OnProperty("spring.kitex")).
		Name("kitex").
		As[gs.Server]()
}
