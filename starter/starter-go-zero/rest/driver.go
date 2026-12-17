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

package StarterGoZeroREST

import (
	"context"

	"github.com/zeromicro/go-zero/core/service"
	"go-spring.org/log"
)

// Driver interface defines how to assemble the go-zero REST server — THE
// extension point for the native run options it is built with and the routes
// it serves. It is a CONTAINER BEAN: the starter registers the bundled
// [DefaultDriver] unconditionally, and the application contributes its own
// Driver bean; spring.go-zero-rest.driver names the one the server is built
// through. Because a custom driver is a bean, it may inject the beans it needs
// — the controllers its routes call — which an init-time seam could not see.
//
// There is one server per process, so the Driver is selected by the
// family-level ${driver} key alone and an empty key means the single Driver
// bean in the container — fine while the bundled [DefaultDriver] is the only
// one, an error once the application contributes its own. Naming a missing
// bean fails startup.
//
// The driver owns the FULL assembly and returns the server ready to serve.
// The bundled [DefaultDriver] is the standard assembly — [NewServer] on the
// native RestConf, no route mounted — so an application contributes a driver.
// Two customization shapes:
//
//   - ADD to the default: call [DefaultDriver.CreateServer] (or embed
//     DefaultDriver), then mount routes and middleware on [Server.REST].
//   - REPLACE the option list: a driver that needs rest.RunOptions — custom
//     404/405 handlers, CORS, file or metrics routes — calls [NewServer] with
//     them (the shared *service.ServiceConf it injects as an optional bean,
//     TagArg("?")), then mounts its routes on the result. RestConf fields are
//     not options: they belong to the native config file.
//
// name is the family name, passed for logs, errors and labels only; the
// effective native service name is [Server.Name]. name is OPAQUE to the
// driver: never branch on it. Per-process differences belong in [Config] and
// in the config file it names.
type Driver interface {
	CreateServer(ctx context.Context, name string, c Config) (*Server, error)
}

// DefaultDriver is the default implementation of the Driver interface: the
// standard assembly with no route mounted. Shared is the process-wide
// *service.ServiceConf the starter applies on top of the file's, when the
// application provides one. It is a bean rather than a nil fallback, so under
// gs the Driver is never nil.
type DefaultDriver struct {
	Shared *service.ServiceConf
}

// CreateServer builds the standard assembly from c and returns it ready to
// serve. A server left on it mounts no route: every path answers 404, visible
// rather than silent.
func (d DefaultDriver) CreateServer(ctx context.Context, name string, c Config) (*Server, error) {
	s, err := NewServer(c, d.Shared)
	if err != nil {
		return nil, err
	}
	log.Debug(ctx, log.TagAppDef, "go-zero REST server constructed", func() []log.Field {
		return []log.Field{
			log.String("name", s.name),
			log.String("addr", c.Addr),
			log.String("driver", c.Driver),
		}
	})
	return s, nil
}
