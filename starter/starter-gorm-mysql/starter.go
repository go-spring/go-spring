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

// Package StarterGormMySql is the gorm+mysql dialect starter. It registers one
// gorm client per entry under "spring.gorm.mysql" — the gs.Module block below is
// that registration, written out here so a reader sees the beans this starter
// contributes — with the shared open/pool/observe/resilience scaffolding
// provided by go-spring.org/starter-gorm. The MySQL-specific pieces — the
// Config + DSN, TLS registration and the service-discovery dialer — live here.
package StarterGormMySql

import (
	"context"
	"fmt"
	"net"
	"sync/atomic"

	"github.com/go-sql-driver/mysql"
	"go-spring.org/cloud/actuator/health"
	"go-spring.org/cloud/discovery"
	"go-spring.org/cloud/governance"
	"go-spring.org/cloud/governance/capability/label"
	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	"go-spring.org/cloud/governance/dataplane/outbound/connpool"
	"go-spring.org/cloud/governance/dataplane/outbound/loadbalance"
	balancer "go-spring.org/cloud/loadbalance"
	"go-spring.org/log"
	"go-spring.org/spring/conf"
	"go-spring.org/spring/gs"
	gormcore "go-spring.org/starter-gorm"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/flatten"
	gormmysql "gorm.io/driver/mysql"
)

// The registration below is written out per dialect starter rather than shared
// through a helper, so a reader of this file sees exactly which beans it
// contributes: one *DB named "mysql.<entry>" plus a paired health.Indicator, per
// entry under spring.gorm.mysql.instances. The construction those beans run —
// build → [gormcore.NewDB] (open, observe, governance, startup ping) — is shared
// in starter-gorm.
func init() {
	gs.Module(gs.OnProperty("spring.gorm.mysql.instances"), func(r gs.BeanProvider, p flatten.Storage) error {
		// Any key an entry does not define falls back to the family-wide
		// "default" bucket: spring.gorm.mysql.default.<k> is the value every entry
		// inherits unless it sets its own.
		p = flatten.WithFallback(p, "spring.gorm.mysql.instances", "spring.gorm.mysql.default")
		return conf.BindEach(p, "${spring.gorm.mysql.instances}", func(name string, c Config) error {
			// The dialect qualifier keeps mysql's instances in their own bean-name
			// space, so two dialects may carry an instance of the same name.
			beanName := "mysql." + name
			r.Provide(func(ctx *gs.ContextProvider, discoveryLabel string, runtime *governance.Runtime) (*gormcore.DB, error) {
				// The wiring tag applies the family-default discovery fallback
				// (discoveryLabel); fold it into the config so the dialect's build
				// reads one label — c.Discovery — and resolves the backend itself,
				// failing construction if it names no bean. "none" is the tag's
				// sentinel for "no backend".
				if discoveryLabel != "" && discoveryLabel != "none" {
					c.Discovery = discoveryLabel
				}
				spec, err := build(ctx.Context, c, runtime)
				if err != nil {
					return nil, err
				}
				return gormcore.NewDB(ctx.Context, "mysql", spec, runtime, c.Ping)
			},
				gs.IndexArg(1, gs.TagArg("${spring.gorm.mysql.instances."+name+".discovery:=${spring.gorm.mysql.default.discovery:=none}}")),
			).Name(beanName).Destroy((*gormcore.DB).Destroy).Caller(1)

			// Contribute a health indicator for this instance unless the user
			// disabled it (health=false), injecting the bean just registered above
			// by name.
			if c.Health {
				r.Provide(func(w *gormcore.DB) *health.Indicator {
					return gormcore.NewClientHealth("gorm:mysql:", name, w)
				}, gs.TagArg(beanName)).Name("gorm:mysql:" + name).Caller(1)
			}
			return nil
		})
	})
}

// tlsSeq makes each registered custom TLS config name unique.
var tlsSeq atomic.Uint64

// build constructs the driver-specific dialector for a Config, handling TLS and
// service-discovery routing, and returns the Spec [gormcore.NewDB] assembles.
//
// When in-process discovery applies (a service name is set and the process is not in mesh mode), the address is resolved
// through the registered discovery backend: a Resolver is bound to a unique
// mysql dial network name and the DSN routes through it, so each new connection
// reaches a live instance and address changes take effect without rebuilding
// the client. In mesh mode a sidecar owns discovery+LB, so the configured Addr
// is used as-is. When c.ServiceName is empty this is a plain Addr dial,
// unchanged from before.
func build(ctx context.Context, c Config, runtime *governance.Runtime) (gormcore.Spec, error) {
	if c.Addr == "" && c.ServiceName == "" {
		return gormcore.Spec{}, errutil.Explain(nil, "gorm mysql: one of addr or service-name must be set")
	}

	log.Debug(ctx, log.TagAppDef, "creating gorm mysql client", func() []log.Field {
		return []log.Field{log.String("addr", c.Addr), log.String("service_name", c.ServiceName), log.String("db", c.DB)}
	})

	var (
		discoCloser func()
		tlsCloser   func()
	)

	// Resolve the TLS DSN parameter. The shared TLS builder returns a fully
	// materialized *tls.Config when TLS is enabled (empty CAFile falls back to
	// the host's system root set; ServerName/InsecureSkipVerify honored), or
	// (nil, nil) when disabled. Register the config with the driver under a
	// unique name and reference it in the DSN as tls=<name>.
	tlsCfg, err := c.TLS.BuildClient()
	if err != nil {
		log.Error(ctx, log.TagAppDef, err, "gorm mysql build TLS failed")
		return gormcore.Spec{}, errutil.Explain(err, "gorm-mysql: build TLS")
	}
	if tlsCfg != nil {
		tlsName := fmt.Sprintf("gstls_%d", tlsSeq.Add(1))
		if err := mysql.RegisterTLSConfig(tlsName, tlsCfg); err != nil {
			return gormcore.Spec{}, err
		}
		c.tlsParam = tlsName
		tlsCloser = func() { mysql.DeregisterTLSConfig(tlsName) }
	}

	dsn := c.DSN()

	service := label.ServiceLabel("gorm:mysql", c.ServiceName, c.Addr)
	// Mesh mode wins over a configured service-name: the sidecar owns
	// discovery+LB, so the configured Addr is dialed as-is.
	useDiscovery := runtime.UsesDiscovery(c.ServiceName)
	var conn *discoveryConn
	if useDiscovery {
		backend, _ := runtime.Directory.Get(c.Discovery)
		if backend == nil {
			return gormcore.Spec{}, errutil.Explain(nil, "gorm mysql: instance routes by service-name but cites discovery backend %q, which names no bean", c.Discovery)
		}
		conn, err = newDiscoveryConn(ctx, c, backend, service, runtime.LoadBalance)
		if err != nil {
			log.Error(ctx, log.TagAppDef, err, "gorm mysql build discovery dialer failed")
			if tlsCloser != nil {
				tlsCloser()
			}
			return gormcore.Spec{}, err
		}
	}
	if useDiscovery {
		// Route the DSN through the registered dialer; Addr becomes a label the
		// dialer ignores since it picks a live endpoint itself.
		dc := c
		dc.Network = conn.netName
		dc.Addr = c.ServiceName
		dsn = dc.DSN()
		discoCloser = func() { stopDiscoveryConn(conn) }
	}

	closers := []func(){}
	if discoCloser != nil {
		closers = append(closers, discoCloser)
	}
	if tlsCloser != nil {
		closers = append(closers, tlsCloser)
	}

	var picker *loadbalance.Chain
	if conn != nil {
		picker = conn.lb
	}
	return gormcore.Spec{
		Dialector:      gormmysql.Open(dsn),
		Picker:         picker,
		Pool:           c.Pool(),
		Service:        service,
		ObserveEnabled: c.ObserveEnabled,
		Closers:        closers,
	}, nil
}

// Discovery dialer — the live-dialer + resolver lifecycle concept. A client can
// be dialed straight from a configured Addr, or (when in-process discovery
// applies) through a discovery resolver whose background watch keeps the
// endpoint set fresh. The resolver is registered under a unique mysql dial
// network name, and its watch is stopped (and the dialer deregistered) via the
// closer [build] attaches to the client.

// netSeq makes each registered mysql dial network name unique, so multiple
// instances discovering the same service never collide.
var netSeq atomic.Uint64

// discoveryConn pairs a live Resolver with the unique mysql dial network name
// it registered, so the closer can stop the watch and deregister the dialer.
type discoveryConn struct {
	netName string
	lb      *loadbalance.Chain
}

// newDiscoveryConn resolves the registered discovery backend for c and registers
// a mysql dialer that routes each new connection through a live endpoint. The
// caller invokes it only when in-process discovery applies
// ([governance.Runtime.UsesDiscovery]); mesh mode dials the configured Addr
// directly instead. The caller owns the lifecycle and must release the conn via
// stopDiscoveryConn. service is the entry's governance label, to which the
// pool's endpoint selection is bound.
func newDiscoveryConn(ctx context.Context, c Config, backend discovery.Discovery, service string, lbMgr *loadbalance.Manager) (*discoveryConn, error) {
	lb, _, err := c.NewPickPool(ctx, backend, service, lbMgr)
	if err != nil {
		return nil, err
	}
	netName := fmt.Sprintf("gsdisco_%s_%d", c.ServiceName, netSeq.Add(1))
	nd := &net.Dialer{}
	// mysql.DialContextFunc is 2-arg: func(ctx, addr string) (net.Conn, error).
	// The addr is ignored; the dialer picks a live endpoint via the chain's
	// current generation.
	mysql.RegisterDialContext(netName, func(ctx context.Context, _ string) (net.Conn, error) {
		// The chain addressing stage stages the peer it picked on the ctx (one
		// pick per round, excluded peers avoided); dial exactly that. The chain
		// settles the outcome - the dial only marks a failure as a connect error.
		// A dial with no staged addr (a warm-up outside any governed call) picks
		// for itself and settles for itself.
		if addr, ok := connpool.DialAddrFrom(ctx); ok {
			// Keep the context the dial handed us, before this hook adds the
			// round's budget: if it ends, the failure is not attributable —
			// and ambiguity resolves against blaming the peer.
			parent := ctx
			// The governance connection budget tightens the dial when the round staged
			// one; the static dial timeout stays the cap for dials outside any
			// governed call.
			if rd, ok := chain.RoundFrom(ctx); ok && rd.ConnectTimeout > 0 {
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, rd.ConnectTimeout)
				defer cancel()
			}
			conn, derr := nd.DialContext(ctx, "tcp", addr)
			if derr != nil {
				// A dial cut off by the context this hook was handed is not
				// connect evidence: the peer was never given a chance to
				// refuse. A driver's own dial budget may live on that context
				// too, so ambiguity resolves against blaming the peer.
				if parent.Err() != nil {
					return nil, fmt.Errorf("%w: %w", parent.Err(), derr)
				}
				return nil, chain.ConnectError(derr)
			}
			return conn, nil
		}
		pick, perr := lb.Pick(ctx, balancer.PickInfo{}, nil)
		if perr != nil {
			return nil, perr
		}
		conn, derr := nd.DialContext(ctx, "tcp", pick.Endpoint.Addr)
		pick.Complete(ctx, derr)
		return conn, derr
	})
	return &discoveryConn{netName: netName, lb: lb}, nil
}

// stopDiscoveryConn deregisters the mysql dialer behind conn. It is the
// close-half of the discovery lifecycle, symmetric with newDiscoveryConn; it is
// a no-op for a nil conn (a client that never had one). The pool's
// endpoint-selection binding is one-way — released with the loadbalance
// authority, not here.
func stopDiscoveryConn(conn *discoveryConn) {
	if conn == nil {
		return
	}
	mysql.DeregisterDialContext(conn.netName)
}
