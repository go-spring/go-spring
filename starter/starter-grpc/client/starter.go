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

// Package StarterGRPCClient is the outbound half of starter-grpc: a §2.2
// config-driven client starter. Each "${spring.grpc-client.<name>}" entry
// becomes one [Client] bean named after the entry, assembled in construction
// (transport credentials, governance executor, and — for a discovery-routed
// entry — its load-balancing chain registered with the manager at wiring).
//
// A discovery-routed entry resolves service-name through the discovery backend
// the entry's ${discovery} key names and balances with this module's resolver
// and picker under the label "grpc:<service-name>"; a fixed-address entry (or
// one in mesh mode) dials addr directly. Unary RPCs run through the governance
// executor under the entry's label.
package StarterGRPCClient

import (
	"context"

	"go-spring.org/cloud/governance/dataplane/outbound"
	"go-spring.org/log"
	"go-spring.org/spring/conf"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/starter"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/flatten"
)

func init() {
	// Component declares what this starter contributes.
	starter.Component("grpc-client",
		starter.Kind("grpc-client"),
		starter.Claims("${spring.grpc-client}", ""),
		starter.Config[Config](),
	)
	// The bundled driver is a DEFAULT bean, not a nil fallback: it is registered
	// unconditionally, so the ctor below can require one — under gs the Driver
	// is never nil. Which Driver an entry uses is the config's call: an
	// application that contributes its own names it in the entry's ${driver}
	// key; nothing is displaced implicitly.
	gs.Provide(func() Driver { return DefaultDriver{} }).Name("DefaultDriver")

	// One gRPC client per configured entry under "${spring.grpc-client}". The
	// prefix names the implementation, so every entry is an instance and no
	// backend discriminator is needed.
	gs.Module(gs.OnProperty("spring.grpc-client"), func(ctx context.Context, r gs.BeanProvider, p flatten.Storage) error {
		// `default-driver` is the one family-level key beside the entries: hidden
		// from the binder through this Storage view, it reaches the entries as
		// the `driver` tag's default.
		p = flatten.WithoutMapKeys(p, "spring.grpc-client", []string{"default-driver"})
		return conf.BindEach(p, "${spring.grpc-client}", func(name string, c Config) error {
			r.Provide(newGRPCClient, gs.ContextArg(),
				gs.ValueArg(name),
				gs.ValueArg(c),
				gs.TagArg(c.Driver),
			).Name(name).Destroy((*Client).Close)
			return nil
		})
	})
}

// newGRPCClient is the gs entry: it warns about an ignored addr when discovery
// owns addressing and dispatches to the injected Driver, which owns the full
// assembly and returns the client complete.
func newGRPCClient(ctx context.Context, name string, c Config, d Driver, runtime *outbound.Runtime) (*Client, error) {
	if runtime.UsesDiscovery(c.ServiceName) && c.Addr != "" {
		log.Warn(ctx, log.TagAppDef, "grpc-client: addr is ignored for an instance with a service-name: the address is resolved via service discovery",
			log.String("addr", c.Addr),
			log.String("service_name", c.ServiceName))
	}
	client, err := d.CreateClient(ctx, name, c, runtime)
	if err != nil {
		log.Error(ctx, log.TagAppDef, err, "grpc-client create client failed", log.String("name", name))
		return nil, errutil.Explain(err, "failed to create grpc client")
	}
	return client, nil
}
