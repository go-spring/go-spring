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
	"context"

	"go-spring.org/log"
)

// Driver interface defines how to assemble the Kitex server — THE extension
// point for the native options it is built with and the services it serves.
// It is a CONTAINER BEAN: the starter registers the bundled [DefaultDriver]
// unconditionally, and the application contributes its own Driver bean;
// spring.kitex.driver names the one the server is built through. Because a
// custom driver is a bean, it may inject the beans it needs — the services it
// registers — which an init-time seam could not see.
//
// There is one server per process, so the Driver is selected by the
// family-level ${driver} key alone and an empty key means the single Driver
// bean in the container — fine while the bundled [DefaultDriver] is the only
// one, an error once the application contributes its own. Naming a missing
// bean fails startup.
//
// The driver owns the FULL assembly and returns the server ready to serve.
// The bundled [DefaultDriver] is the standard assembly — [NewServer] with
// [Config.ServerOptions] only, no service registered — so an application
// contributes a driver. Two customization shapes:
//
//   - ADD to the default: call [DefaultDriver.CreateServer] (or embed
//     DefaultDriver), then register services on [Server.Server]. Services can
//     be registered until Run starts, so this covers them.
//   - REPLACE the option list: options exist only when the server is built,
//     so a driver that needs native server.Options — a TLS listener, a
//     registry, a tracer, a suite, middleware — calls [NewServer] with them
//     (they are appended after the configured ones), then registers its
//     services on the result.
//
// name is the family name, passed for logs, errors and labels only. name is
// OPAQUE to the driver: never branch on it. Per-process differences belong in
// [Config].
type Driver interface {
	CreateServer(ctx context.Context, name string, c Config) (*Server, error)
}

// DefaultDriver is the default implementation of the Driver interface: the
// standard assembly with no extra option and no service registered. It is a
// bean rather than a nil fallback, so under gs the Driver is never nil.
type DefaultDriver struct{}

// CreateServer builds the standard assembly from c and returns it ready to
// serve. A server left on it registers no service: visible rather than silent.
func (DefaultDriver) CreateServer(ctx context.Context, name string, c Config) (*Server, error) {
	s, err := NewServer(c)
	if err != nil {
		return nil, err
	}
	log.Debug(ctx, log.TagAppDef, "kitex server constructed", func() []log.Field {
		return []log.Field{
			log.String("name", name),
			log.String("addr", c.Addr),
			log.String("driver", c.Driver),
		}
	})
	return s, nil
}
