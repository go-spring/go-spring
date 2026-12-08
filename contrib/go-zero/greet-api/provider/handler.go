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

package main

import (
	"github.com/zeromicro/go-zero/rest"
	"go-spring.org/spring/gs"
	StarterGoZeroREST "go-spring.org/starter-go-zero/rest"
)

func init() {
	// starter-go-zero/rest registers nothing: the application exports the
	// server bean, gated on the address like every other gs.Server, and
	// mounts the goctl-generated route table through the HandlerRegister it
	// passes in.
	gs.Provide(NewServer, gs.IndexArg(0, gs.TagArg("${spring.go-zero.rest.server}"))).
		Export(gs.As[gs.Server]()).Condition(gs.OnProperty("spring.go-zero.rest.server.addr"))
}

// NewServer builds the go-zero rest.Server from ${spring.go-zero.rest.server}
// and hands it the goctl-generated route table backed by the injected
// GreetLogic bean.
func NewServer(cfg StarterGoZeroREST.Config, l *GreetLogic) (*StarterGoZeroREST.Server, error) {
	return StarterGoZeroREST.NewServer(cfg, func(server *rest.Server) {
		RegisterHandlers(server, &ServiceContext{Logic: l})
	})
}
