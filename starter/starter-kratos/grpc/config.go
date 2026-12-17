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
package StarterKratosGRPC

import (
	"time"

	kgrpc "github.com/go-kratos/kratos/v2/transport/grpc"
)

// Config is one kratos gRPC server instance's listen and transport settings, bound
// from ${spring.kratos-grpc.<name>}. Addr must be explicitly configured;
// the server does not start without it. Network empty means kratos' default
// (tcp); Timeout is the transport's per-request timeout.
type Config struct {
	// Driver names the [Driver] bean that assembles this instance, selected by
	// bean name. An entry that does not set it inherits the family-level key
	// `spring.kratos-grpc.default-driver` (set once for every entry); an empty value
	// means the single Driver bean in the container — fine while the bundled
	// [DefaultDriver] is the only one, an error once the application contributes
	// its own. Naming a bean that does not exist fails construction.
	Driver string `value:"${driver:=${spring.kratos-grpc.default-driver:=}}"`

	Addr    string        `value:"${addr}" expr:"$ != ''"`
	Name    string        `value:"${name:=kratos-grpc}"`
	Network string        `value:"${network:=}"`
	Timeout time.Duration `value:"${timeout:=1s}"`
}

// ServerOptions maps the bound Config onto kgrpc.ServerOption values for the
// transport server NewServer builds.
func (c Config) ServerOptions() []kgrpc.ServerOption {
	opts := []kgrpc.ServerOption{kgrpc.Address(c.Addr)}
	if c.Network != "" {
		opts = append(opts, kgrpc.Network(c.Network))
	}
	if c.Timeout != 0 {
		opts = append(opts, kgrpc.Timeout(c.Timeout))
	}
	return opts
}
