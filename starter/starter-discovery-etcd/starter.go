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

// Package StarterDiscoveryEtcd adapts etcd as a service registry. Each
// ${spring.discovery.<name>} entry becomes ONE backend bean named
// "etcd.<name>" serving both sides of the naming idiom: the write side (a
// discovery.Registry collected by the discovery registration core, which registers
// this instance once the app is ready and deregisters it on shutdown) and the
// read side (a discovery.Discovery consumers cite by the bean's name). Blank-
// import the package and configure one entry per etcd cluster:
//
//	spring.discovery.main.endpoints=127.0.0.1:2379
//	spring.registration.service-name=orders
//	spring.registration.addr=10.0.0.5:8080
//
// It exists for VM / bare-metal / hybrid deployments where the platform does
// not register instances for you. In pure Kubernetes the platform already
// registers every Pod behind a Service, so you would use
// starter-discovery-k8s (the family's discovery-only backend) to *discover*
// peers and not register at all. RPC-framework provider
// registration is out of scope and stays framework-native (starter/DESIGN §3);
// this starter publishes a plain instance (any transport) to etcd.
//
// Each instance is written under a key bound to its own lease and kept alive by
// a background keep-alive. If the process dies without deregistering, the lease
// expires and etcd deletes the key - self-healing without a reaper.
//
// The registration core - the single discoveryServer bean that publishes into
// every configured center (across backends) - lives in cloud/discovery, which
// this package imports anyway, so it exists exactly once per process.
package StarterDiscoveryEtcd

import (
	"context"

	"go-spring.org/cloud/actuator/health"
	"go-spring.org/cloud/discovery"
	"go-spring.org/cloud/governance/controlplane/registration"
	"go-spring.org/log"
	"go-spring.org/spring/conf"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/starter"
	StarterEtcd "go-spring.org/starter-etcd"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/flatten"
)

func init() {
	// Component declares what this starter contributes.
	starter.Component("discovery-etcd",
		starter.Kind("discovery"),
		starter.Claims("${spring.discovery}", "etcd"),
		starter.Config[EtcdConfig](),
	)
	// One NAMED bean per spring.discovery.<name>.backend=etcd entry.
	// conf.BindByBackend binds only the entries whose `backend` is etcd, so
	// another backend's entry is never validated against this schema; one name
	// is one entry, so names cannot collide across backends. The bean is named
	// by the instance alone, the label a client starter cites to pick this
	// backend, and the discovery registration core collects the same bean (as
	// a discovery.Registry) into the single publication lifecycle.
	gs.Module(gs.OnProperty("spring.discovery"), func(ctx context.Context, r gs.BeanProvider, p flatten.Storage) error {
		claimed, err := conf.BindByBackend[EtcdConfig](p, "${spring.discovery}", "etcd")
		if err != nil {
			return err
		}
		for name, c := range claimed {
			if !c.Enabled {
				continue
			}
			r.Provide(newEtcdBackend,
				gs.IndexArg(1, gs.ValueArg(c)),
				gs.IndexArg(2, gs.ValueArg(name)),
			).Name(name).
				As[discovery.Discovery]().As[discovery.Registry]().As[gs.PreStopper]().
				Destroy((*etcdBackend).Close)

			// Contribute a health indicator for this cluster unless the user
			// disabled it (health=false), injecting the backend registered
			// above by name. It runs the same Status check as the startup
			// probe.
			if c.Health {
				r.Provide(func(b *etcdBackend) *health.Indicator {
					return &health.Indicator{
						Name: "discovery-etcd:" + name,
						Probe: func(ctx context.Context) error {
							return b.cli.Probe(ctx)
						},
					}
				}, gs.TagArg(name)).Name("discovery-etcd:" + name)
			}
		}
		return nil
	})
}

var (
	// starterTag identifies logs emitted by the etcd discovery starter.
	starterTag = log.RegisterAppTag("discovery_etcd", "")
)

// obsSystem is this backend's value for the discovery instrumentation's
// "system" attribute and log field.
const obsSystem = "etcd"

// etcdBackend is ONE configured discovery center: the ${spring.discovery.<name>}
// entry made a bean. It owns the single etcd client for that cluster (probed at
// construction, closed by the bean destructor) and serves both halves of the
// naming idiom through it:
//
//   - discovery.Registry — the write side. The discovery registration core collects
//     every backend's registry (across all backends) and drives them through
//     one publication lifecycle.
//   - discovery.Discovery — the read side. Consumers cite this bean by its
//     name ("etcd.<name>") through their discovery key; the bean is lazy, so
//     an app that never cites it pays nothing for the read half.
//
// Read and write share the entry's key-prefix, so they can never diverge.
type etcdBackend struct {
	reg  *etcdRegistry
	disc *etcdDiscovery

	// obs and regObs are this entry's two observability layers: the read-side
	// sync observer (data plane) and the registration observer (control plane).
	// They are independent by design and both are closed by the bean destructor.
	obs    discovery.Observer
	regObs registration.Observer

	// bgCancel ends the discovery half's background watches. It is the signal
	// that separates "the backend is closing" from "a watch failed": the watch
	// loop re-arms on failure, so without a lifetime signal of its own it would
	// keep re-arming against a closed client for as long as the process lived.
	bgCancel context.CancelFunc

	// cli is the concrete client this entry owns. The data-plane halves hold
	// only the narrow seams (client.go); the control-plane calls that have no
	// behaviour worth faking — the health probe's Status and the bean
	// destructor's Close — stay here, on the real client.
	cli *StarterEtcd.Client
}

// newEtcdBackend builds the client and, when Ping is set, probes the cluster.
// The probe is the fail-fast: a misconfigured or unreachable cluster fails
// startup here, once per entry. With Ping off (the default) construction skips
// the probe so a cluster that is not up yet does not entry startup.
//
// ctx is the application's context: the entry's logs, its startup probe and
// the lifetime context of its watch loops all derive from it.
func newEtcdBackend(ctx *gs.ContextProvider, c EtcdConfig, name string, discFactory discovery.ObserverFactory, regFactory registration.ObserverFactory) (*etcdBackend, error) {
	if discFactory == nil {
		return nil, errutil.Explain(nil, "discovery: observer factory is required")
	}
	if regFactory == nil {
		return nil, errutil.Explain(nil, "registration: observer factory is required")
	}
	if len(c.Endpoints) == 0 {
		return nil, errutil.Explain(nil, "discovery-etcd: endpoints is required")
	}
	cli, err := StarterEtcd.New(c.Settings)
	if err != nil {
		log.Error(ctx.Context, starterTag, err, "create etcd client failed", log.Strings("endpoints", c.Endpoints))
		return nil, errutil.Explain(err, "discovery-etcd: failed to create etcd client")
	}
	if c.Ping {
		// The probe honors the ctx it is given; the budget is this entry's own
		// `ping-timeout`, never a number of the starter's own.
		pctx, cancel := context.WithTimeout(ctx.Context, c.PingTimeout)
		defer cancel()
		if err := cli.Probe(pctx); err != nil {
			_ = cli.Close()
			return nil, err
		}
	}
	kv := cli
	obs, err := discFactory.New(obsSystem, name)
	if err != nil {
		_ = cli.Close()
		return nil, err
	}
	regObs, err := regFactory.New(obsSystem, name)
	if err != nil {
		_ = cli.Close()
		return nil, err
	}
	reg, err := newEtcdRegistry(ctx.Context, c, kv, regObs)
	if err != nil {
		_ = cli.Close()
		return nil, err
	}
	bgCtx, bgCancel := context.WithCancel(ctx.Context)
	return &etcdBackend{
		reg:      reg,
		disc:     &etcdDiscovery{client: kv, keyPrefix: c.KeyPrefix, bgCtx: bgCtx, entries: map[string]*serviceEntry{}, obs: obs},
		obs:      obs,
		regObs:   regObs,
		bgCancel: bgCancel,
		cli:      cli,
	}, nil
}

// Close releases the entry's client. It is the bean destructor.
func (b *etcdBackend) Close() error {
	if b == nil || b.cli == nil {
		return nil
	}
	// Retire the watch loops before the client they read through goes away, so
	// they exit on their lifetime signal rather than reading a closed client.
	b.bgCancel()
	// Explain(nil, ...) BUILDS an error rather than passing one through, so it
	// must only be reached with a real cause: wrapping unconditionally here
	// reported a failure on every clean shutdown.
	if err := b.cli.Close(); err != nil {
		return errutil.Explain(err, "discovery-etcd: close backend client")
	}
	return nil
}

// PreStop drops this entry's gauge callbacks before any server stops: the
// entry is the unit that owns them, so nothing of it may keep reporting once
// the process is on its way down.
func (b *etcdBackend) PreStop(ctx context.Context) {
	_ = b.obs.Close()
	_ = b.regObs.Close()
}

// Register publishes inst into this cluster (the lease + keep-alive protocol,
// registry.go).
func (b *etcdBackend) Register(ctx context.Context, inst discovery.Instance) error {
	return b.reg.Register(ctx, inst)
}

// Deregister removes inst from this cluster. Idempotent.
func (b *etcdBackend) Deregister(ctx context.Context, inst discovery.Instance) error {
	return b.reg.Deregister(ctx, inst)
}

// UpdateWeight re-advertises inst with a new weight on its existing lease.
func (b *etcdBackend) UpdateWeight(ctx context.Context, inst discovery.Instance, weight int) error {
	return b.reg.UpdateWeight(ctx, inst, weight)
}

// Resolve serves snapshots of the instances published under this cluster's
// key prefix.
func (b *etcdBackend) Resolve(ctx context.Context, name string) ([]discovery.Endpoint, error) {
	return b.disc.Resolve(ctx, name)
}
