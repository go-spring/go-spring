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

package StarterGoFrameHTTP

import (
	"context"

	"github.com/gogf/gf/v2/frame/g"
	"go-spring.org/log"
)

// Driver interface defines how to assemble one goframe HTTP instance — THE
// extension point, and the only place service registration and native options
// live: the starter registers nothing. It is a CONTAINER BEAN: the starter
// registers the bundled [DefaultDriver] unconditionally, and an application may
// contribute its own Driver bean — the entry's ${driver} key decides which one
// an instance uses. Because a custom driver is a bean, it may inject the
// handlers and beans it needs at wiring time.
//
// Every instance under ${spring.goframe-http} is built through a Driver.
// When several Driver beans coexist, each instance selects one by name via its
// ${driver} key (spring.goframe-http.<name>.driver = <bean-name>); the
// key may stay empty only while the bundled [DefaultDriver] is the sole Driver
// bean — once the application contributes its own, leaving it empty is an
// ambiguity error that names the candidates — and naming a missing bean fails
// startup. name is the instance's own name, so one driver serving several
// instances can tell them apart.
//
// The driver owns the FULL assembly and returns the [Server] complete — the
// native server with its services registered. The bundled [DefaultDriver] is
// the standard assembly: a bare *ghttp.Server named by [Config.Name] on Addr, with no route group and no middleware. Two customization shapes:
//
//   - ADD to the default: call [DefaultDriver.CreateServer] (or embed
//     DefaultDriver), then mount route groups and middleware on `Server.HTTP()`.
//   - REPLACE: build the *ghttp.Server your own way (`g.Server(c.Name)` with the address and the options you mean) and return it through [NewServer]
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
	svr := g.Server(c.Name)
	svr.SetAddr(c.Addr)
	log.Debug(ctx, log.TagAppDef, "create goframe HTTP server success", func() []log.Field {
		return []log.Field{log.String("name", name), log.String("addr", c.Addr)}
	})
	return NewServer(svr), nil
}
