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
	"net"

	"github.com/cloudwego/kitex/pkg/rpcinfo"
	"github.com/cloudwego/kitex/server"
	"go-spring.org/stdlib/errutil"
)

// Config is the Kitex server's settings, bound from ${spring.kitex}. Addr must
// be explicitly configured; there is one server per process, so there is no
// instance name in the key family.
type Config struct {
	Addr string `value:"${addr}" expr:"$ != ''"`
	Name string `value:"${name:=kitex}"`
	// CompatibleUnaryMiddleware turns on server.WithCompatibleMiddlewareForUnary,
	// which thrift-generated services need for the generated middleware chain.
	CompatibleUnaryMiddleware bool `value:"${compatible-unary-middleware:=false}"`

	// RegisterFunc names the [RegisterFunc] bean that registers this server's
	// services. Empty means the single RegisterFunc bean in the container — an
	// error once several exist, then name the one to use. Naming a bean that
	// does not exist fails construction.
	RegisterFunc string `value:"${register-func:=}"`
}

// ServerOptions maps the bound Config onto kitex server.Option values: the
// listen address and the service name, plus the compatible-unary-middleware
// switch when it is on. [NewServer] applies them before the application's
// [OptionsFunc], which appends its own options.
func (c Config) ServerOptions() ([]server.Option, error) {
	addr, err := net.ResolveTCPAddr("tcp", c.Addr)
	if err != nil {
		return nil, errutil.Explain(err, "kitex: resolve addr %s", c.Addr)
	}
	opts := []server.Option{
		server.WithServiceAddr(addr),
		server.WithServerBasicInfo(&rpcinfo.EndpointBasicInfo{
			ServiceName: c.Name,
		}),
	}
	if c.CompatibleUnaryMiddleware {
		opts = append(opts, server.WithCompatibleMiddlewareForUnary())
	}
	return opts, nil
}
