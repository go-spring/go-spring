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

// Package StarterDiscoveryConsul adapts Consul as a service registry. Each
// ${spring.discovery.<name>} entry becomes ONE backend bean named
// "consul.<name>" serving both sides of the naming idiom: the write side (a
// discovery.Registry collected by the discovery registration core, which registers
// this instance once the app is ready and deregisters it on shutdown) and the
// read side (a discovery.Discovery consumers cite by the bean's name).
// Blank-import the package and configure one entry per Consul agent:
//
//	spring.discovery.main.address=127.0.0.1:8500
//	spring.registration.service-name=orders
//	spring.registration.addr=10.0.0.5:8080
//
// It exists for VM / bare-metal / hybrid deployments where the platform does
// not register instances for you. In pure Kubernetes the platform already
// registers every Pod behind a Service, so you would use
// starter-discovery-k8s (the family's discovery-only backend) to *discover*
// peers and not register at all. RPC-framework provider
// registration is out of scope and stays framework-native (starter/DESIGN §3);
// this starter publishes a plain instance (any transport) to Consul.
//
// The registration core - the single discoveryServer bean that publishes into
// every configured center (across backends) - lives in cloud/discovery, which
// this package imports anyway, so it exists exactly once per process.
package StarterDiscoveryConsul

import (
	"context"

	"go-spring.org/cloud/actuator/health"
	"go-spring.org/cloud/discovery"
	"go-spring.org/cloud/governance/controlplane/registration"
	"go-spring.org/log"
	"go-spring.org/spring/conf"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/starter"
	StarterConsul "go-spring.org/starter-consul"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/flatten"
)

func init() {
	// Component declares what this starter contributes.
	starter.Component("discovery-consul",
		starter.Kind("discovery"),
		starter.Claims("${spring.discovery}", "consul"),
		starter.Config[ConsulConfig](),
	)
	// One NAMED bean per spring.discovery.<name>.backend=consul entry.
	// conf.BindByBackend binds only the entries whose `backend` is consul, so
	// another backend's entry is never validated against this schema; one name
	// is one entry, so names cannot collide across backends. The bean is named
	// by the instance alone, the label a client starter cites to pick this
	// backend, and the discovery registration core collects the same bean (as
	// a discovery.Registry) into the single publication lifecycle.
	gs.Module(gs.OnProperty("spring.discovery"), func(ctx context.Context, r gs.BeanProvider, p flatten.Storage) error {
		claimed, err := conf.BindByBackend[ConsulConfig](p, "${spring.discovery}", "consul")
		if err != nil {
			return err
		}
		for name, c := range claimed {
			if !c.Enabled {
				continue
			}
			r.Provide(newConsulBackend,
				gs.IndexArg(1, gs.ValueArg(c)),
				gs.IndexArg(2, gs.ValueArg(name)),
			).Name(name).
				As[discovery.Discovery]().As[discovery.Registry]().As[gs.PreStopper]().
				Destroy((*consulBackend).Close)

			// Contribute a health indicator for this agent unless the user
			// disabled it (health=false), injecting the backend registered
			// above by name.
			if c.Health {
				r.Provide(func(b *consulBackend) *health.Indicator {
					return &health.Indicator{
						Name:  "discovery-consul:" + name,
						Probe: b.probe,
					}
				}, gs.TagArg(name)).Name("discovery-consul:" + name)
			}
		}
		return nil
	})
}

// obsSystem is this backend's value for the discovery instrumentation's
// "system" attribute, so one dashboard can compare discovery centers.
const obsSystem = "consul"

// starterTag identifies logs emitted by the consul discovery starter.
var starterTag = log.RegisterAppTag("discovery_consul", "")

// consulBackend is ONE configured discovery center: the
// ${spring.discovery.<name>} entry made a bean. It owns the single
// Consul api client for that agent (probed at construction) and serves both
// halves of the naming idiom through it: the write side (a
// discovery.Registry collected by the discovery registration core) and the read
// side (a discovery.Discovery consumers cite by the bean's name
// "consul.<name>"; lazy, so an app that never cites it pays nothing for the
// read half). Both sides resolve the same agent, so read and write can never
// diverge.
//
// The Consul api client holds no resources that need releasing (it is an HTTP
// client wrapper with no Close), so the bean destructor only stops the
// discovery half's background queries.
type consulBackend struct {
	reg  *consulRegistry
	disc *consulDiscovery

	// obs and regObs are this entry's two observability layers: the read-side
	// sync observer (data plane) and the registration observer (control plane).
	// They are independent by design and both are closed by the bean destructor.
	obs    discovery.Observer
	regObs registration.Observer
}

// newConsulBackend builds the client and, when Ping is set, probes the agent.
// The probe is the fail-fast: a misconfigured or unreachable agent fails
// startup here, once per entry. With Ping off (the default) construction skips
// it.
//
// ctx is the application's context: the entry's logs, its startup probe and
// the lifetime context of its watch loops all derive from it.
func newConsulBackend(ctx *gs.ContextProvider, c ConsulConfig, name string, discFactory discovery.ObserverFactory, regFactory registration.ObserverFactory) (*consulBackend, error) {
	if discFactory == nil {
		return nil, errutil.Explain(nil, "discovery: observer factory is required")
	}
	if regFactory == nil {
		return nil, errutil.Explain(nil, "registration: observer factory is required")
	}
	client, err := StarterConsul.New(c.Settings)
	if err != nil {
		log.Error(ctx.Context, starterTag, err, "create consul client failed", log.String("address", c.Address))
		return nil, errutil.Explain(err, "discovery-consul: create client for %s", c.Address)
	}
	if c.Ping {
		// The shared connectivity check: one catalog read (agent reachable, token
		// valid). The budget is this entry's own `ping-timeout`.
		pctx, cancel := context.WithTimeout(ctx.Context, c.PingTimeout)
		defer cancel()
		if err := client.Probe(pctx); err != nil {
			return nil, err
		}
	}
	obs, err := discFactory.New(obsSystem, name)
	if err != nil {
		return nil, err
	}
	regObs, err := regFactory.New(obsSystem, name)
	if err != nil {
		return nil, err
	}
	reg, err := newConsulRegistry(c, client, regObs)
	if err != nil {
		return nil, err
	}
	disc := newConsulDiscovery(ctx.Context, client, "", obs)
	log.Debug(ctx.Context, starterTag, "consul backend ready", func() []log.Field {
		return []log.Field{log.String("address", c.Address)}
	})
	return &consulBackend{reg: reg, disc: disc, obs: obs, regObs: regObs}, nil
}

// Close stops the discovery half's background blocking queries. It is the
// bean destructor; the Consul api client needs no closing.
func (b *consulBackend) Close() error {
	if b == nil || b.disc == nil {
		return nil
	}
	b.disc.Close()
	return nil
}

// PreStop drops this entry's gauge callbacks before any server stops: the
// entry owns them, so nothing of it may keep reporting once the process is on
// its way down.
func (b *consulBackend) PreStop(ctx context.Context) {
	_ = b.obs.Close()
	_ = b.regObs.Close()
}

// Register publishes inst into this agent (the TTL-check heartbeat protocol,
// registry.go).
func (b *consulBackend) Register(ctx context.Context, inst discovery.Instance) error {
	return b.reg.Register(ctx, inst)
}

// Deregister removes inst from this agent. Idempotent.
func (b *consulBackend) Deregister(ctx context.Context, inst discovery.Instance) error {
	return b.reg.Deregister(ctx, inst)
}

// UpdateWeight re-advertises inst with a new weight.
func (b *consulBackend) UpdateWeight(ctx context.Context, inst discovery.Instance, weight int) error {
	return b.reg.UpdateWeight(ctx, inst, weight)
}

// Resolve serves snapshots of the healthy instances this agent reports.
func (b *consulBackend) Resolve(ctx context.Context, name string) ([]discovery.Endpoint, error) {
	return b.disc.Resolve(ctx, name)
}

// probe reports this agent's health for the entry's health.Indicator: one
// catalog listing, the same check the startup probe runs, repeated on demand.
func (b *consulBackend) probe(ctx context.Context) error {
	if err := b.reg.client.Probe(ctx); err != nil {
		return errutil.Explain(err, "discovery-consul: probe agent")
	}
	return nil
}
