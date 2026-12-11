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

package StarterGRPCServer

import (
	"context"

	"go-spring.org/log"
	"google.golang.org/grpc"
)

// Driver interface defines how to assemble one gRPC server instance — THE
// extension point, and the only place service registration, interceptors and
// server options live: the starter registers nothing. It is a CONTAINER BEAN:
// the starter registers the bundled [DefaultDriver] unconditionally, and an
// application may contribute its own Driver bean — the entry's ${driver} key
// decides which one an instance uses. Because a custom driver is a bean, it may
// inject the service implementations it needs at wiring time.
//
// Every instance under ${spring.grpc} is built through a Driver. When several
// Driver beans coexist, each instance selects one by name via its ${driver} key
// (spring.grpc.<name>.driver = <bean-name>); the key may stay empty only while
// the bundled [DefaultDriver] is the sole Driver bean — once the application
// contributes its own, leaving it empty is an ambiguity error that names the
// candidates — and naming a missing bean fails startup. name is the instance's
// own name, so one driver serving several instances can tell them apart.
//
// The driver owns the FULL assembly and returns the [Server] complete — the
// grpc.Server with its services registered. The bundled [DefaultDriver] is
// the standard assembly: a bare *grpc.Server (no interceptor, no health
// service) built from [Config.ServerOptions]. Two customization shapes:
//
//   - ADD to the default: call [DefaultDriver.CreateServer] (or embed
//     DefaultDriver), then register services on [Server.GRPC].
//
//   - REPLACE: call [Config.ServerOptions] for the transport options, append
//     your own, build the grpc.Server and return it through [NewServer].
//
// It returns an error when assembly fails (a misconfigured TLS block fails
// here, at construction, instead of at startup).
type Driver interface {
	CreateServer(ctx context.Context, name string, c Config) (*Server, error)
}

// DefaultDriver is the default implementation of the Driver interface: the
// standard assembly with no interceptor and no registered service.
type DefaultDriver struct{}

// CreateServer builds a bare *grpc.Server from c.
func (DefaultDriver) CreateServer(ctx context.Context, name string, c Config) (*Server, error) {
	opts, err := c.ServerOptions()
	if err != nil {
		return nil, err
	}
	log.Debug(ctx, log.TagAppDef, "create grpc server success", func() []log.Field {
		return []log.Field{log.String("name", name), log.String("addr", c.Addr)}
	})
	return NewServer(c.Addr, grpc.NewServer(opts...)), nil
}
