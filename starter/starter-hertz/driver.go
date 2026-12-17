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

package StarterHertz

import (
	"context"

	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/cloudwego/hertz/pkg/common/config"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/errutil"
)

// Driver interface defines how to build a Hertz server — THE extension point
// for customizing server assembly. It is a CONTAINER BEAN: the starter
// registers the bundled [DefaultDriver] unconditionally, and the application
// (or a company / umbrella starter) contributes its own Driver bean — the
// entry's ${driver} key decides which one a server is built through. Because a
// custom driver is a bean, it may inject the beans it needs — a repository the
// routes call, a middleware the company mandates — which an init-time seam
// could not see.
//
// Every server under ${spring.hertz} is built through the Driver bean its
// ${driver} key selects. When several Driver beans coexist, each entry selects
// one by name via its ${driver} key (spring.hertz.<name>.driver = <bean-name>);
// the key may stay empty only while the bundled [DefaultDriver] is the sole
// Driver bean — once the application contributes its own, leaving it empty is
// an ambiguity error that names the candidates — and naming a missing bean
// fails startup. A family-level spring.hertz.default-driver sets the choice
// once for every entry.
//
// The driver owns the FULL assembly and returns the server ready to serve —
// engine, routes, middleware and TLS are all live on return. The
// bundled [DefaultDriver] is the standard assembly (a bare engine built from
// Config: address, timeouts, TLS); it mounts no route, so an application that wants its
// routes served contributes a driver. Two customization shapes:
//
//   - ADD to the default: call [DefaultDriver.CreateServer] (or embed
//     DefaultDriver), then mount routes, middleware and engine tuning on the
//     live engine [Server.Hertz] returns.
//   - REPLACE: build the [Server] your own way — your own server.Hertz with
//     the config.Options you choose, a wrapped transport — through [NewServer];
//     you own what the
//     standard assembly would have done, including the lifecycle contract
//     ([Server.Run] binds before the ready signal, [Server.Stop] drains).
//
// name is the config entry's key (spring.hertz.<name>), passed as an argument
// rather than carried on Config — Config stays a pure projection of the entry's
// properties, and the instance name is the map key, not a value in it. name is
// OPAQUE to the driver: use it for logs, errors and labels, and pass it down to
// what it builds — but never branch on it. Per-instance differences belong in
// [Config]; a server with different routes belongs to another Driver bean,
// selected by the entry's ${driver} key.
type Driver interface {
	CreateServer(ctx context.Context, name string, c Config) (*Server, error)
}

// DefaultDriver is the default implementation of the Driver interface: the
// standard assembly with no route and no middleware mounted. It is a bean
// rather than a nil fallback, so under gs the Driver is never nil.
type DefaultDriver struct{}

// CreateServer builds the standard assembly from c — a bare engine whose
// address, timeouts and (when requested) server-side TLS config are set as
// construction options — and returns it ready to serve.
//
// A misconfigured TLS block is a construction error, so a bad configuration
// stops startup instead of surfacing on the first request.
func (DefaultDriver) CreateServer(ctx context.Context, name string, c Config) (*Server, error) {
	// The engine takes its listener settings as construction options, so the
	// standard assembly is this option list; a driver that wants more of
	// hertz's config.Option builds its own server.New with them (REPLACE).
	opts := []config.Option{
		server.WithHostPorts(c.Addr),
		server.WithReadTimeout(c.ReadTimeout),
		server.WithWriteTimeout(c.WriteTimeout),
		server.WithIdleTimeout(c.IdleTimeout),
	}
	if c.TLS.Enabled {
		tlsCfg, err := c.TLS.BuildServer()
		if err != nil {
			return nil, errutil.Explain(err, "hertz: build TLS")
		}
		opts = append(opts, server.WithTLS(tlsCfg))
	}
	svr := NewServer(name, c.Addr, server.New(opts...))

	// Diagnostic only: Run logs the serving start at info, but a startup that
	// fails while wiring a later server never gets there, and this line then
	// shows what was already built.
	log.Debug(ctx, serverTag, "hertz server constructed", func() []log.Field {
		return []log.Field{
			log.String("name", name),
			log.String("addr", c.Addr),
			log.String("driver", c.Driver),
		}
	})
	return svr, nil
}

var _ gs.Server = (*Server)(nil)
