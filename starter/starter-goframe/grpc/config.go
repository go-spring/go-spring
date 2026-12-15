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

package StarterGoFrameGRPC

import "github.com/gogf/gf/contrib/rpc/grpcx/v2"

// Config is one goframe gRPC server instance's listen settings, bound from
// ${spring.goframe-grpc.<name>}. Addr must be explicitly configured; the
// server does not start without it.
type Config struct {
	// RegisterFunc names the [RegisterFunc] bean that registers this instance's
	// services. It is required: a configured entry without one fails at
	// startup. Empty means the single RegisterFunc bean in the container — fine
	// while it is the only one, an error once the application contributes
	// several (then name the one to use). Naming a bean that does not exist
	// fails construction. One bean may serve several instances when its
	// function dispatches on the name it is handed.
	RegisterFunc string `value:"${register-func:=}"`

	Addr string `value:"${addr}" expr:"$ != ''"`
	Name string `value:"${name:=goframe}"`
}

// GrpcServerConfig maps the bound Config onto the *grpcx.GrpcServerConfig the
// server is built from. NewServer appends the application's OptionsFunc on top.
func (c Config) GrpcServerConfig() *grpcx.GrpcServerConfig {
	cfg := grpcx.Server.NewConfig()
	cfg.Name = c.Name
	cfg.Address = c.Addr
	return cfg
}
