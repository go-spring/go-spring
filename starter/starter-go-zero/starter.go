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

// Package StarterGoZero loads the process-wide go-zero service.ServiceConf that
// the rest and zrpc server starters (go-spring.org/starter-go-zero/rest and
// go-spring.org/starter-go-zero/zrpc) share. It registers no server itself.
//
// When "spring.go-zero.config-file" is set, [NewServiceConf] loads the native
// file with go-zero's own conf.Load and provides the result as a
// *service.ServiceConf bean named "go-zero-service-conf"; a Server bean that
// wants it injects it as an optional bean. [Config] carries that one key.
// [ApplyServiceConf] overlays the shared conf onto a protocol server's own
// ServiceConf while preserving its Name.
package StarterGoZero

import (
	"go-spring.org/spring/gs"
	"go-spring.org/spring/starter"
)

func init() {
	starter.Component("go-zero",
		starter.Kind("go-zero"),
		starter.Claims("${spring.go-zero}", ""),
		starter.Config[Config](),
	)

	gs.Provide(NewServiceConf,
		gs.IndexArg(0, gs.TagArg("${spring.go-zero}")),
	).Condition(gs.OnProperty("spring.go-zero")).
		Name("go-zero-service-conf")
}
