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

// Package StarterDiscoveryNacos adapts Nacos as a service registry. Each
// spring.discovery.<name>.backend=nacos entry becomes ONE backend bean named
// "<name>" serving both sides of the naming idiom: the write side (a
// discovery.Registry collected by the discovery registration core, which registers
// this instance once the app is ready and deregisters it on shutdown) and the
// read side (a discovery.Discovery consumers cite by the bean's name).
// Blank-import the package and configure one entry per Nacos server:
//
//	spring.discovery.main.backend=nacos
//	spring.discovery.main.server=127.0.0.1:8848
//	spring.registration.service-name=orders
//	spring.registration.addr=10.0.0.5:8080
//
// It exists for VM / bare-metal / hybrid deployments where the platform does
// not register instances for you. In pure Kubernetes the platform already
// registers every Pod behind a Service, so you would use
// starter-discovery-k8s (the family's discovery-only backend) to *discover*
// peers and not register at all. RPC-framework provider
// registration is out of scope and stays framework-native (starter/DESIGN §3);
// this starter publishes a plain instance (any transport) to Nacos. It is the
// registry counterpart to starter-config-nacos's config role - the two are
// separate starters with separate config prefixes.
//
// The registration core - the single discoveryServer bean that publishes into
// every configured center (across backends) - lives in cloud/discovery, which
// this package imports anyway, so it exists exactly once per process.
package StarterDiscoveryNacos

import (
	"context"
	"strings"

	"go-spring.org/cloud/actuator/health"
	"go-spring.org/cloud/discovery"
	"go-spring.org/cloud/governance/controlplane/registration"
	"go-spring.org/log"
	"go-spring.org/spring/conf"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/starter"
	StarterNacos "go-spring.org/starter-nacos"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/flatten"
)

func init() {
	// Component declares what this starter contributes.
	starter.Component("discovery-nacos",
		starter.Kind("discovery"),
		starter.Claims("${spring.discovery}", "nacos"),
		starter.Config[NacosConfig](),
	)
	// One NAMED bean per spring.discovery.<name>.backend=nacos entry: the bean
	// is named by the instance alone, the label a client starter cites to pick
	// this backend for discovery, and the discovery registration core collects
	// the same bean (as a discovery.Registry) into the single publication
	// lifecycle. conf.BindByBackend binds only the entries whose `backend` is
	// nacos, so another backend's entry is never validated against this schema;
	// one name is one entry, so names cannot collide across backends.
	gs.Module(gs.OnProperty("spring.discovery"), func(ctx context.Context, r gs.BeanProvider, p flatten.Storage) error {
		claimed, err := conf.BindByBackend[NacosConfig](p, "${spring.discovery}", "nacos")
		if err != nil {
			return err
		}
		for name, c := range claimed {
			if !c.Enabled {
				continue
			}
			r.Provide(newNacosBackend,
				gs.IndexArg(1, gs.ValueArg(c)),
				gs.IndexArg(2, gs.ValueArg(name)),
			).Name(name).
				As[discovery.Discovery]().As[discovery.Registry]().As[gs.PreStopper]().
				Destroy((*nacosBackend).Close)

			// Contribute a health indicator for this server unless the user
			// disabled it (health=false), injecting the backend registered
			// above by name.
			if c.Health {
				r.Provide(func(b *nacosBackend) *health.Indicator {
					return &health.Indicator{Name: "discovery-nacos:" + name, Probe: b.probe}
				}, gs.TagArg(name)).Name("discovery-nacos:" + name)
			}
		}
		return nil
	})
}

var (
	// starterTag identifies logs emitted by the nacos discovery starter.
	starterTag = log.RegisterAppTag("discovery_nacos", "")
)

// obsSystem is this backend's value for the discovery instrumentation's
// "system" attribute, so one dashboard can compare discovery centers.
const obsSystem = "nacos"

// nacosBackend is ONE configured discovery center: one spring.discovery.<name>
// entry with backend=nacos, made a bean. It owns the single Nacos
// naming client for that server (probed at construction, closed by the bean
// destructor) and serves both halves of the naming idiom through it: the
// write side (a discovery.Registry collected by the discovery registration core)
// and the read side (a discovery.Discovery consumers cite by the bean's name
// the instance name; lazy, so an app that never cites it pays nothing for the
// read half). Both sides resolve within the entry's namespace/group/cluster,
// so read and write can never diverge.
type nacosBackend struct {
	reg  *nacosRegistry
	disc *nacosDiscovery

	// obs and regObs are this entry's two observability layers: the read-side
	// sync observer (data plane) and the registration observer (control plane).
	// They are independent by design and both are closed by the bean destructor.
	obs    discovery.Observer
	regObs registration.Observer

	// namespace/group scope the health probe's one-service listing the same
	// way the startup probe scopes it.
	namespace string
	group     string
}

// newNacosBackend builds both observer halves, then the naming client
// (probing the server when Ping is set). The probe is the fail-fast: a misconfigured or
// unreachable Nacos fails startup here, once per entry; with Ping off (the
// default) construction skips it.
//
// ctx is the application's context: the entry's logs, its startup probe and
// the lifetime context of its push callbacks all derive from it.
func newNacosBackend(ctx *gs.ContextProvider, c NacosConfig, name string, discFactory discovery.ObserverFactory, regFactory registration.ObserverFactory) (*nacosBackend, error) {
	if discFactory == nil {
		return nil, errutil.Explain(nil, "discovery: observer factory is required")
	}
	if regFactory == nil {
		return nil, errutil.Explain(nil, "registration: observer factory is required")
	}
	obs, err := discFactory.New(obsSystem, name)
	if err != nil {
		return nil, err
	}
	regObs, err := regFactory.New(obsSystem, name)
	if err != nil {
		return nil, err
	}
	// The client is built last. It is the only thing here that has to be
	// closed again, and nothing after it can fail.
	client, err := newNamingClient(ctx.Context, c)
	if err != nil {
		return nil, err
	}
	reg := newNacosRegistry(c, client, regObs)
	log.Debug(ctx.Context, starterTag, "nacos backend ready", func() []log.Field {
		return []log.Field{log.String("servers", strings.Join(c.Servers, ",")), log.String("group", c.Group)}
	})
	return &nacosBackend{
		reg:       reg,
		disc:      newNacosDiscovery(ctx.Context, client, c.Group, c.Cluster, obs),
		obs:       obs,
		regObs:    regObs,
		namespace: c.Namespace,
		group:     c.Group,
	}, nil
}

// probe reports this server's health for the entry's health.Indicator: the
// same [StarterNacos.NamingClient.Probe] the startup check runs, repeated on
// demand.
func (b *nacosBackend) probe(ctx context.Context) error {
	return b.reg.client.Probe(ctx, b.namespace, b.group)
}

// Close releases the entry's client. It is the bean destructor.
func (b *nacosBackend) Close() error {
	if b == nil || b.disc == nil || b.disc.client == nil {
		return nil
	}
	_ = b.disc.client.Close()
	return nil
}

// PreStop drops this entry's gauge callbacks before any server stops: the
// entry owns them, so nothing of it may keep reporting once the process is on
// its way down.
func (b *nacosBackend) PreStop(ctx context.Context) {
	_ = b.obs.Close()
	_ = b.regObs.Close()
}

// Register publishes inst into this server's namespace/group.
func (b *nacosBackend) Register(ctx context.Context, inst discovery.Instance) error {
	return b.reg.Register(ctx, inst)
}

// Deregister removes inst from this server. Idempotent.
func (b *nacosBackend) Deregister(ctx context.Context, inst discovery.Instance) error {
	return b.reg.Deregister(ctx, inst)
}

// UpdateWeight re-advertises inst with a new weight.
func (b *nacosBackend) UpdateWeight(ctx context.Context, inst discovery.Instance, weight int) error {
	return b.reg.UpdateWeight(ctx, inst, weight)
}

// Resolve serves snapshots of the instances in this server's
// namespace/group/cluster.
func (b *nacosBackend) Resolve(ctx context.Context, name string) ([]discovery.Endpoint, error) {
	return b.disc.Resolve(ctx, name)
}

// newNamingClient builds a Nacos naming client for the entry's config and,
// when Ping is set, probes it with a one-service listing. It is the single
// construction path behind the backend. The shared tls.* entry maps onto the
// SDK's TLS option only when enabled, so an untouched config behaves exactly
// as before.
func newNamingClient(ctx context.Context, c NacosConfig) (*StarterNacos.NamingClient, error) {
	client, err := StarterNacos.NewNamingClient(c.Settings)
	if err != nil {
		log.Error(ctx, starterTag, err, "create nacos naming client failed", log.String("servers", strings.Join(c.Servers, ",")))
		return nil, errutil.Explain(err, "discovery-nacos: create naming client for %s", strings.Join(c.Servers, ","))
	}
	if c.Ping {
		if err := client.Probe(ctx, c.Namespace, c.Group); err != nil {
			return nil, err
		}
	}
	return client, nil
}
