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
	"sync/atomic"

	"github.com/cloudwego/hertz/pkg/app/server"
	hertzconfig "github.com/cloudwego/hertz/pkg/common/config"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/errutil"
)

// serverTag tags this starter's server logs.
var serverTag = log.RegisterAppTag("hertz", "server")

// Server is the bean that assembles a Hertz [Instance]. Every entry
// spring.hertz.<name> requires exactly one Server bean, named <name>;
// [NewInstance] is the standard assembly an application's Server bean builds
// on.
//
// The name a Server receives is OPAQUE: it identifies the entry and is
// good for logs and labels only. A server with different routes is another
// Server bean, named after its own entry.
type Server interface {
	Build(ctx context.Context, name string, config Config, runtime *inbound.Runtime) (*Instance, error)
}

// Instance is what a Hertz server serves with: the engine, which owns its
// listener, and the address it listens on. TLS, when enabled, is already
// inside the engine.
type Instance struct {
	Hertz *server.Hertz
	Addr  string
}

// NewInstance builds the standard [Instance]: a Hertz engine configured from
// config — address, timeouts and TLS when enabled. It mounts no route or
// middleware; a Server bean calls it and adds what the application owns.
// Invalid TLS configuration fails construction.
func NewInstance(config Config) (*Instance, error) {
	opts := []hertzconfig.Option{
		server.WithHostPorts(config.Addr),
		server.WithReadTimeout(config.ReadTimeout),
		server.WithWriteTimeout(config.WriteTimeout),
		server.WithIdleTimeout(config.IdleTimeout),
	}
	if config.TLS.Enabled {
		tlsConfig, err := config.TLS.BuildServer()
		if err != nil {
			return nil, errutil.Explain(err, "hertz: build TLS")
		}
		opts = append(opts, server.WithTLS(tlsConfig))
	}
	return &Instance{Hertz: server.New(opts...), Addr: config.Addr}, nil
}

// ServerStarter adapts a Hertz [Instance] to the Go-Spring server lifecycle.
type ServerStarter struct {
	name     string
	instance *Instance
	// stopped is set by Stop. The engine reports its own listener being closed
	// by Shutdown as an accept error out of Run; the flag tells Run that this
	// is the normal end of a server rather than a failure.
	stopped atomic.Bool
}

// NewServerStarter wraps a Hertz [Instance] for the Go-Spring lifecycle.
func NewServerStarter(name string, instance *Instance) *ServerStarter {
	return &ServerStarter{name: name, instance: instance}
}

// Run serves after Go-Spring signals readiness and blocks until the engine stops.
func (s *ServerStarter) Run(ctx context.Context, sig gs.ReadySignal) error {
	<-sig.TriggerAndWait()

	log.Info(ctx, serverTag, "hertz server starting",
		log.String("name", s.name), log.String("addr", s.instance.Addr))

	if err := s.instance.Hertz.Run(); err != nil && !s.stopped.Load() {
		log.Error(ctx, serverTag, err, "hertz server failed",
			log.String("name", s.name), log.String("addr", s.instance.Addr))
		return errutil.Explain(err, "hertz: serve server %q", s.name)
	}
	log.Debug(ctx, serverTag, "hertz server stopped", nil)
	return nil
}

// Stop gracefully shuts down the Hertz engine.
func (s *ServerStarter) Stop(ctx context.Context) error {
	log.Info(ctx, serverTag, "hertz server shutting down",
		log.String("name", s.name), log.String("addr", s.instance.Addr))
	s.stopped.Store(true)
	return s.instance.Hertz.Shutdown(ctx)
}
