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
	"context"

	"go-spring.org/log"
	"go-spring.org/spring/gs"
)

// Driver interface defines how to assemble the tRPC server — THE extension
// point for registering the services it serves. It is a CONTAINER BEAN: the
// starter registers the bundled [DefaultDriver] unconditionally, and the
// application contributes its own Driver bean; spring.trpc.driver names the
// one the server is built through. Because a custom driver is a bean, it may
// inject the beans it needs — the services it registers — which an init-time
// seam could not see.
//
// There is one server per process (tRPC-Go holds one framework Config), so
// the Driver is selected by the family-level ${driver} key alone and an empty
// key means the single Driver bean in the container — fine while the bundled
// [DefaultDriver] is the only one, an error once the application contributes
// its own. Naming the key is also what makes the process a server: without
// it no server bean exists, and a process that only calls tRPC services
// contributes a [SetupFunc] instead.
//
// The driver owns the FULL assembly and returns the server ready to serve.
// The bundled [DefaultDriver] is the standard assembly — [NewServer] on the
// configured file, no service registered — so an application contributes a
// driver that registers its services. tRPC options override the file, as they
// do upstream: a driver that needs some calls [NewServer] with them (REPLACE
// of the option list), then registers its services on the embedded
// *server.Server.
//
//	name is the family name, passed for logs, errors and labels only. name is
//	OPAQUE to the driver: never branch on it. Per-process differences belong
//	in [Config] and in the trpc_go.yaml it names.
type Driver interface {
	CreateServer(ctx context.Context, name string, c Config) (*Server, error)
}

// DefaultDriver is the default implementation of the Driver interface: the
// standard assembly with no service registered. It is a bean rather than a nil
// fallback, so under gs the Driver is never nil.
type DefaultDriver struct{}

// CreateServer builds the standard assembly from c — the server the configured
// trpc_go.yaml describes — and returns it ready to serve. A server left on it
// registers no service: every call fails with "service not found", visible
// rather than silent.
func (DefaultDriver) CreateServer(ctx context.Context, name string, c Config) (*Server, error) {
	s, err := NewServer(c)
	if err != nil {
		return nil, err
	}
	log.Debug(ctx, serverTag, "trpc server constructed", func() []log.Field {
		return []log.Field{
			log.String("name", name),
			log.String("conf", c.Conf),
			log.String("driver", c.Driver),
		}
	})
	return s, nil
}

var _ gs.Server = (*Server)(nil)
