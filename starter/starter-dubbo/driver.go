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

package StarterDubbo

import (
	"context"

	"dubbo.apache.org/dubbo-go/v3/global"
	"dubbo.apache.org/dubbo-go/v3/server"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/errutil"
)

// Driver interface defines how to build one dubbo server — THE extension point
// for customizing server assembly. It is a CONTAINER BEAN: the starter
// registers the bundled [DefaultDriver] unconditionally, and the application
// (or a company / umbrella starter) contributes its own Driver bean — the
// entry's ${driver} key decides which one a server is built through. Because a
// custom driver is a bean, it may inject the beans it needs — the services it
// registers, the company's filters — which an init-time seam could not see.
//
// Every server under ${spring.dubbo.server} is built through the Driver bean
// its ${driver} key selects. When several Driver beans coexist, each entry
// selects one by name via its ${driver} key (spring.dubbo.server.<name>.driver
// = <bean-name>); the key may stay empty only while the bundled [DefaultDriver]
// is the sole Driver bean — once the application contributes its own, leaving
// it empty is an ambiguity error that names the candidates — and naming a
// missing bean fails startup. A family-level spring.dubbo.server.default-driver
// sets the choice once for every server.
//
// The driver owns the FULL assembly and returns the server ready to serve.
// The bundled [DefaultDriver] is the standard assembly — [Assembly.NewServer]
// on the entry's [ServerConfig] and the process-level instance, no service
// registered — so an application contributes a driver. Two customization
// shapes:
//
//   - ADD to the default: inject the [Assembly] bean and call
//     [Assembly.NewServer], then register services on [Server.Native].
//     Services can be registered until the server serves.
//   - REPLACE the server options: the same call with native server.Options,
//     appended after the protocol and provider ones, then register the
//     services on the result.
//
// DefaultDriver itself is what an entry with no Driver of the application's
// own resolves to; an application driver never constructs it, because the
// assembly lives in the Assembly bean.
//
// name is the config entry's key (spring.dubbo.server.<name>), passed as an
// argument rather than carried on ServerConfig — ServerConfig stays a pure
// projection of the entry's properties, and the instance name is the map key,
// not a value in it. name is OPAQUE to the driver: use it for logs, errors and
// labels, and pass it down to what it builds — but never branch on it.
// Per-server differences belong in [ServerConfig]; a server with different
// services belongs to another Driver bean, selected by the entry's ${driver}
// key.
type Driver interface {
	CreateServer(ctx context.Context, name string, c ServerConfig) (*Server, error)
}

// Assembly is the exported building block of the REPLACE shape: the
// process-level instance together with what the standard server assembly needs
// from it. The starter registers it as a bean ("dubbo.assembly") beside the
// [DefaultDriver]; a driver that supplies its own server.Options injects it and
// calls [Assembly.NewServer]. It exposes one method on purpose — the instance's
// effective options stay private to the starter.
type Assembly struct {
	b *instanceBundle
}

// NewServer builds one server on the process-level instance from c, applying
// the entry's protocol config and the file's provider defaults, then any opts
// handed in, and returns it ready to serve with no service registered. It is
// what [DefaultDriver.CreateServer] returns.
//
// An unresolvable Addr, an ambiguous protocol match or an error from the
// instance's server construction is a construction error, so a bad
// configuration stops startup instead of surfacing on the first call.
func (a *Assembly) NewServer(name string, c ServerConfig, opts ...server.ServerOption) (*Server, error) {
	b := a.b
	proto, err := serverProtocol(c, b.opts)
	if err != nil {
		return nil, err
	}
	// One protocol per server: the file may declare several protocol configs,
	// but each server serves only the kind its entry names.
	srvOpts := []server.ServerOption{
		server.SetServerProtocols(map[string]*global.ProtocolConfig{name: proto}),
	}
	// Instance.NewServer forwards application, registries, protocols and the
	// observability blocks, but not provider. Without this the file's
	// provider: defaults — including provider.filter, provider.services and
	// the retry/cluster defaults — would be silently dropped.
	if b.opts != nil && b.opts.Provider != nil {
		srvOpts = append(srvOpts, server.SetServerProvider(b.opts.Provider.Clone()))
	}
	svr, err := b.ins.NewServer(append(srvOpts, opts...)...)
	if err != nil {
		return nil, errutil.Explain(err, "dubbo: create server %q", name)
	}
	log.Debug(context.Background(), serverTag, "dubbo server constructed", func() []log.Field {
		return []log.Field{
			log.String("name", name),
			log.String("protocol", proto.Name),
			log.String("addr", c.Addr),
			log.String("driver", c.Driver),
		}
	})
	return &Server{
		name: name,
		addr: c.Addr,
		svr:  svr,
		done: make(chan struct{}),
	}, nil
}

// DefaultDriver is the default implementation of the Driver interface: the
// standard assembly with no service registered. It is a bean rather than a nil
// fallback, so under gs the Driver is never nil.
type DefaultDriver struct {
	A *Assembly
}

// CreateServer builds the standard assembly from c and returns it ready to
// serve. A server left on it registers no service: every call fails with
// "service not found", visible rather than silent.
func (d DefaultDriver) CreateServer(_ context.Context, name string, c ServerConfig) (*Server, error) {
	return d.A.NewServer(name, c)
}

var _ gs.Server = (*Server)(nil)
