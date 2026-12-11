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

// Config is one Kitex server instance's listen settings, bound from
// ${spring.kitex.<name>}. Addr must be explicitly configured; the instance
// does not exist without it.
type Config struct {
	// Driver names the [Driver] bean that assembles this instance, selected by bean
	// name. Empty means the single Driver bean in the container — fine while the
	// bundled [DefaultDriver] is the only one, an error once the application
	// contributes its own (then name the one to use). Naming a bean that does not
	// exist fails construction.
	Driver string `value:"${driver:=}"`

	Addr string `value:"${addr}" expr:"$ != ''"`
	Name string `value:"${name:=kitex}"`
	// CompatibleUnaryMiddleware turns on server.WithCompatibleMiddlewareForUnary,
	// which thrift-generated services need for the generated middleware chain.
	CompatibleUnaryMiddleware bool `value:"${compatible-unary-middleware:=false}"`
}

// ServerOptions maps the bound Config onto kitex server.Option values: the
// listen address and the service name, plus the compatible-unary-middleware
// switch when it is on. It is how a Driver that REPLACES the standard
// assembly still honors the entry's config.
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
