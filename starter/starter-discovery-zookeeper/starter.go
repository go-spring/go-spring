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

// Package StarterDiscoveryZookeeper adapts ZooKeeper as a service registry.
// Each ${spring.discovery.<name>} entry becomes ONE backend bean named after
// the instance (e.g. "main") serving both sides of the naming idiom: the write
// side (a discovery.Registry collected by the discovery registration core, which
// registers this instance once the app is ready and deregisters it on
// shutdown) and the read side (a discovery.Discovery consumers cite by the
// bean's name). Blank-import the package and configure one entry per
// ensemble:
//
//	spring.discovery.main.servers=127.0.0.1:2181
//	spring.registration.service-name=orders
//	spring.registration.addr=10.0.0.5:8080
//
// It exists for VM / bare-metal / hybrid deployments where the platform does
// not register instances for you. In pure Kubernetes the platform already
// registers every Pod behind a Service, so you would use
// starter-discovery-k8s (the family's discovery-only backend) to *discover*
// peers and not register at all. RPC-framework provider
// registration is out of scope and stays framework-native (starter/DESIGN §3);
// this starter publishes a plain instance (any transport) to ZooKeeper.
//
// Each instance is written as an ephemeral znode. An ephemeral node lives only
// as long as the client session, so if the process dies without deregistering,
// ZooKeeper removes the node once the session expires - self-healing without a
// reaper.
//
// The registration core - the single discoveryServer bean that publishes into
// every configured center (across backends) - lives in cloud/discovery, which
// this package imports anyway, so it exists exactly once per process.
package StarterDiscoveryZookeeper

import (
	"context"
	"crypto/tls"
	"net"
	"time"

	"github.com/go-zookeeper/zk"
	"go-spring.org/cloud/actuator/health"
	"go-spring.org/cloud/discovery"
	"go-spring.org/cloud/governance/controlplane/registration"
	"go-spring.org/log"
	"go-spring.org/spring/conf"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/starter"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/flatten"
)

func init() {
	// Component declares what this starter contributes.
	starter.Component("discovery-zookeeper",
		starter.Kind("discovery"),
		starter.Claims("${spring.discovery}", "zookeeper"),
		starter.Config[ZookeeperConfig](),
	)
	// One NAMED bean per spring.discovery.<name>.backend=zookeeper entry.
	// conf.BindByBackend binds only the entries whose `backend` is zookeeper, so
	// another backend's entry is never validated against this schema; one name
	// is one entry, so names cannot collide across backends. The bean is named
	// by the instance alone, the label a client starter cites to pick this
	// backend, and the discovery registration core collects the same bean (as
	// a discovery.Registry) into the single publication lifecycle.
	gs.Module(gs.OnProperty("spring.discovery"), func(ctx context.Context, r gs.BeanProvider, p flatten.Storage) error {
		claimed, err := conf.BindByBackend[ZookeeperConfig](p, "${spring.discovery}", "zookeeper")
		if err != nil {
			return err
		}
		for name, c := range claimed {
			if !c.Enabled {
				continue
			}
			r.Provide(newZkBackend, gs.IndexArg(0, gs.ContextArg()),
				gs.IndexArg(1, gs.ValueArg(c)),
				gs.IndexArg(2, gs.ValueArg(name)),
			).Name(name).
				As[discovery.Discovery]().As[discovery.Registry]().As[gs.PreStopper]().
				Destroy((*zkBackend).Close)

			// Contribute a health indicator for this ensemble unless the user
			// disabled it (health=false), injecting the backend registered
			// above by name.
			if c.Health {
				r.Provide(func(b *zkBackend) *health.Indicator {
					return &health.Indicator{Name: "discovery-zookeeper:" + name, Probe: b.probe}
				}, gs.TagArg(name)).Name("discovery-zookeeper:" + name)
			}
		}
		return nil
	})
}

// obsSystem is this backend's value for the discovery instrumentation's
// "system" attribute, so one dashboard can compare discovery centers.
const obsSystem = "zookeeper"

var (
	// starterTag identifies logs emitted by the zookeeper discovery starter.
	starterTag = log.RegisterAppTag("discovery_zookeeper", "")
)

// zkBackend is ONE configured discovery center: the
// ${spring.discovery.<name>} entry made a bean. It owns the single
// ZooKeeper session for that ensemble (probed at construction, closed by the
// bean destructor) and serves both halves of the naming idiom through it: the
// write side (a discovery.Registry collected by the discovery registration core)
// and the read side (a discovery.Discovery consumers cite by the bean's name —
// the instance name; lazy, so an app that never cites it pays nothing for
// the read half). Both sides share the entry's base-path, so read and write
// can never diverge.
type zkBackend struct {
	reg  *zkRegistry
	disc *zkDiscovery

	// obs and regObs are this entry's two observability layers: the read-side
	// sync observer (data plane) and the registration observer (control plane).
	// They are independent by design and both are closed by the bean destructor.
	obs    discovery.Observer
	regObs registration.Observer

	// conn is the session this entry created and owns. The registry and the
	// discovery watchers both read through it; nothing else in the process
	// holds it, so Close is what releases it.
	conn *zk.Conn
}

// newZkBackend builds the session (probing the ensemble when Ping is set) and
// both halves. The probe is the fail-fast: a misconfigured or unreachable
// ensemble fails startup here, once per entry; with Ping off (the default)
// construction skips it.
func newZkBackend(ctx context.Context, c ZookeeperConfig, name string, discFactory discovery.ObserverFactory, regFactory registration.ObserverFactory) (*zkBackend, error) {
	conn, events, err := connectZookeeper(ctx, c)
	if err != nil {
		return nil, err
	}
	obs, err := discFactory.New(obsSystem, name)
	if err != nil {
		conn.Close()
		return nil, err
	}
	regObs, err := regFactory.New(obsSystem, name)
	if err != nil {
		conn.Close()
		return nil, err
	}
	reg, err := newZookeeperRegistry(ctx, c, conn, events, regObs)
	if err != nil {
		conn.Close()
		return nil, err
	}
	disc := newZookeeperDiscovery(ctx, c, conn, obs)
	return &zkBackend{
		reg:    reg,
		disc:   disc,
		obs:    obs,
		regObs: regObs,
		conn:   conn,
	}, nil
}

// Close releases the entry's session. It is the bean destructor. The background
// loops are stopped first, so they retire on their own signal instead of
// racing the session close — the discovery watchers in particular cannot infer
// shutdown from a connection error, which is indistinguishable from a
// reconnect they are expected to survive.
func (b *zkBackend) Close() error {
	b.reg.Close()
	b.disc.Close()
	b.conn.Close()
	return nil
}

// PreStop drops this entry's gauge callbacks before any server stops: the
// entry owns them, so nothing of it may keep reporting once the process is on
// its way down.
func (b *zkBackend) PreStop(ctx context.Context) {
	_ = b.obs.Close()
	_ = b.regObs.Close()
}

// Register publishes inst into this ensemble (the ephemeral-znode protocol,
// registry.go).
func (b *zkBackend) Register(ctx context.Context, inst discovery.Instance) error {
	return b.reg.Register(ctx, inst)
}

// Deregister removes inst from this ensemble. Idempotent.
func (b *zkBackend) Deregister(ctx context.Context, inst discovery.Instance) error {
	return b.reg.Deregister(ctx, inst)
}

// UpdateWeight re-advertises inst with a new weight.
func (b *zkBackend) UpdateWeight(ctx context.Context, inst discovery.Instance, weight int) error {
	return b.reg.UpdateWeight(ctx, inst, weight)
}

// Resolve serves snapshots of the instances published under this ensemble's
// base path.
func (b *zkBackend) Resolve(ctx context.Context, name string) ([]discovery.Endpoint, error) {
	return b.disc.Resolve(ctx, name)
}

// probe reports this ensemble's health for the entry's health.Indicator: one
// Exists call, the same check the startup probe runs, repeated on demand.
func (b *zkBackend) probe(ctx context.Context) error {
	if _, _, err := b.reg.conn.Exists("/"); err != nil {
		return errutil.Explain(err, "discovery-zookeeper: probe ensemble")
	}
	return nil
}

// connectZookeeper dials the ensemble for c, applies digest auth when set, and
// when Ping is set probes it (an Exists call blocks until the session connects)
// so an unreachable ensemble fails startup rather than surfacing on the first
// operation. The returned channel is the connection's event stream (session
// state changes and watch events), which the registry's session monitor waits
// on instead of polling Conn.State.
func connectZookeeper(ctx context.Context, c ZookeeperConfig) (*zk.Conn, <-chan zk.Event, error) {
	conn, events, err := dialZookeeper(c)
	if err != nil {
		log.Error(ctx, starterTag, err, "connect zookeeper failed", log.Strings("servers", c.Servers))
		return nil, nil, errutil.Explain(err, "discovery-zookeeper: connect to %v", c.Servers)
	}
	if c.Username != "" || c.Password != "" {
		if err := conn.AddAuth("digest", []byte(c.Username+":"+c.Password)); err != nil {
			conn.Close()
			return nil, nil, errutil.Explain(err, "discovery-zookeeper: add digest auth")
		}
	}
	if c.Ping {
		// Fail-fast probe: an Exists call blocks until the session connects (or
		// the session timeout elapses), so an unreachable ensemble surfaces at
		// boot.
		if _, _, err := conn.Exists("/"); err != nil {
			conn.Close()
			return nil, nil, errutil.Explain(err, "discovery-zookeeper: startup probe failed for %v", c.Servers)
		}
	}
	return conn, events, nil
}

// dialZookeeper opens the session to c's ensemble: through a TLS dialer built
// from the tls block when it is enabled, through the library's plain TCP
// dialer otherwise. Every (re)connection the library makes goes through the
// same dialer, so a session that migrates to another server stays on TLS.
func dialZookeeper(c ZookeeperConfig) (*zk.Conn, <-chan zk.Event, error) {
	tlsCfg, err := c.TLS.BuildClient()
	if err != nil {
		return nil, nil, errutil.Explain(err, "discovery-zookeeper: build tls")
	}
	if tlsCfg == nil {
		return zk.Connect(c.Servers, c.SessionTimeout)
	}
	return zk.Connect(c.Servers, c.SessionTimeout, zk.WithDialer(tlsDialer(tlsCfg)))
}

// tlsDialer adapts tlsCfg to the library's Dialer shape: it dials within the
// timeout the library hands it (its own connect timeout) and completes the
// TLS handshake before returning the connection.
func tlsDialer(tlsCfg *tls.Config) zk.Dialer {
	return func(network, address string, timeout time.Duration) (net.Conn, error) {
		d := &tls.Dialer{NetDialer: &net.Dialer{Timeout: timeout}, Config: tlsCfg}
		return d.Dial(network, address)
	}
}
