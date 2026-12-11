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
	"context"

	"github.com/zeromicro/go-zero/zrpc"
	"go-spring.org/log"
)

// Driver interface defines how to assemble one go-zero zrpc instance — THE
// extension point, and the only place service registration and native options
// live: the starter registers nothing. It is a CONTAINER BEAN: the starter
// registers the bundled [DefaultDriver] unconditionally, and an application may
// contribute its own Driver bean — the entry's ${driver} key decides which one
// an instance uses. Because a custom driver is a bean, it may inject the
// handlers and beans it needs at wiring time.
//
// Every instance under ${spring.go-zero-zrpc} is built through a Driver.
// When several Driver beans coexist, each instance selects one by name via its
// ${driver} key (spring.go-zero-zrpc.<name>.driver = <bean-name>); the
// key may stay empty only while the bundled [DefaultDriver] is the sole Driver
// bean — once the application contributes its own, leaving it empty is an
// ambiguity error that names the candidates — and naming a missing bean fails
// startup. name is the instance's own name, so one driver serving several
// instances can tell them apart.
//
// The driver owns the FULL assembly and returns the [Server] complete — the
// native server with its services registered. The bundled [DefaultDriver] is
// the standard assembly: a bare *zrpc.RpcServer built from [Config.RpcServerConf], with no register callback. Two customization shapes:
//
//   - ADD to the default: call [DefaultDriver.CreateServer] (or embed
//     DefaultDriver), then add interceptors or gRPC server options on
//     `Server.ZRPC()`. zrpc has no service-registration handle, so a server
//     that serves anything is the REPLACE shape.
//   - REPLACE: call [Config.RpcServerConf], tune it, build the server with
//     `zrpc.MustNewServer(conf, register)` and return it through [NewServer].
//     This is the only shape that registers services, and the one that sets
//     native fields the starter's three keys do not bind — the etcd registry
//     (RpcServerConf.Etcd), timeouts, auth, TLS and the go-zero agents.
//
// It returns an error when assembly fails, at construction instead of at
// startup.
type Driver interface {
	CreateServer(ctx context.Context, name string, c Config) (*Server, error)
}

// DefaultDriver is the default implementation of the Driver interface: the
// standard assembly with nothing registered.
type DefaultDriver struct{}

// CreateServer builds the native server from c.
func (DefaultDriver) CreateServer(ctx context.Context, name string, c Config) (*Server, error) {
	svr := zrpc.MustNewServer(c.RpcServerConf(), nil)
	log.Debug(ctx, log.TagAppDef, "create go-zero zrpc server success", func() []log.Field {
		return []log.Field{log.String("name", name), log.String("addr", c.Addr)}
	})
	return NewServer(c, svr), nil
}
