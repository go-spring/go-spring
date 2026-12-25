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

// Package StarterGormMySQL is the gorm+mysql dialect starter. It registers one
// gorm client per "spring.gorm" entry whose backend is mysql — the gs.Module
// block below is that registration, written out here so a reader sees the beans
// this starter contributes — with the shared open/pool/observe/resilience
// scaffolding provided by go-spring.org/starter-gorm. The MySQL-specific pieces
// — the Config + DSN, TLS registration and the service-discovery dialer — live
// here.
package StarterGormMySQL

import (
	"context"
	"database/sql"
	"fmt"
	"net"
	"sync/atomic"

	"github.com/go-sql-driver/mysql"
	"go-spring.org/cloud/actuator/health"
	"go-spring.org/cloud/discovery"
	"go-spring.org/cloud/governance/capability/label"
	"go-spring.org/cloud/governance/dataplane/outbound"
	"go-spring.org/cloud/governance/dataplane/outbound/loadbalance"
	"go-spring.org/log"
	"go-spring.org/spring/conf"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/starter"
	gormcore "go-spring.org/starter-gorm"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/flatten"
	gormmysql "gorm.io/driver/mysql"
)

// The registration below is written out per dialect starter rather than shared
// through a helper, so a reader of this file sees exactly which beans it
// contributes: one *DB named after its entry plus a paired health.Indicator, per
// "spring.gorm" entry whose backend is mysql. The construction those beans run —
// build → [gormcore.NewDB] (open, observe, governance, startup ping) — is shared
// in starter-gorm.
func init() {
	// Component declares what this starter contributes: the mysql share of the
	// "spring.gorm" capability family.
	starter.Component("gorm-mysql",
		starter.Kind("gorm"),
		starter.Claims("${spring.gorm}", "mysql"),
		starter.Config[Config](),
	)
	gs.Module(gs.OnProperty("spring.gorm"), func(r gs.BeanProvider, p flatten.Storage) error {
		// Register one client per entry whose backend names mysql. The family
		// prefix names the capability, so the implementation is a value of the
		// entry and the bean is named by the instance alone.
		claimed, err := conf.BindByBackend[Config](p, "${spring.gorm}", "mysql")
		if err != nil {
			return err
		}
		for name, c := range claimed {
			r.Provide(func(ctx *gs.ContextProvider, runtime *outbound.Runtime) (*gormcore.DB, error) {
				spec, err := build(ctx.Context, c, runtime)
				if err != nil {
					return nil, err
				}
				return gormcore.NewDB(ctx.Context, "mysql", spec, runtime, c.Ping)
			}).Name(name).Destroy((*gormcore.DB).Destroy)

			// Contribute a health indicator for this instance unless the user
			// disabled it (health=false), injecting the bean just registered above
			// by name.
			if c.Health {
				r.Provide(func(w *gormcore.DB) *health.Indicator {
					return gormcore.NewClientHealth("gorm:mysql:", name, w)
				}, gs.TagArg(name)).Name("gorm:mysql:" + name)
			}
		}
		return nil
	})
}

// tlsSeq makes each registered custom TLS config name unique.
var tlsSeq atomic.Uint64

// build constructs the driver-specific dialector for a Config, handling TLS and
// service-discovery routing, and returns the Spec [gormcore.NewDB] assembles.
//
// When in-process discovery applies (a service name is set and the process is
// not in mesh mode), the client is opened over the first live endpoint and armed
// with a per-endpoint opener: gormcore routes every governed round to the pool of
// the peer that round picked, so a retry lands on another node and a republished
// endpoint set takes effect without a restart. In mesh mode a sidecar owns
// discovery+LB, so the configured Addr is used as-is. When c.ServiceName is
// empty this is a plain Addr dial, unchanged from before.
func build(ctx context.Context, c Config, runtime *outbound.Runtime) (gormcore.Spec, error) {
	if c.Addr == "" && c.ServiceName == "" {
		return gormcore.Spec{}, errutil.Explain(nil, "gorm mysql: one of addr or service-name must be set")
	}

	// When in-process discovery owns the address, a configured addr can never
	// take effect — say so instead of dropping it silently. (In mesh mode the
	// sidecar owns discovery, so it is the service-name that is ignored; that
	// is the documented, shared-config case and stays quiet.)
	if runtime.UsesDiscovery(c.ServiceName) && c.Addr != "" {
		log.Warn(ctx, log.TagAppDef, "gorm mysql: addr is ignored for an instance with a service-name: the address is resolved via service discovery",
			log.String("addr", c.Addr),
			log.String("service_name", c.ServiceName))
	}

	log.Debug(ctx, log.TagAppDef, "creating gorm mysql client", func() []log.Field {
		return []log.Field{log.String("addr", c.Addr), log.String("db", c.DB)}
	})

	var tlsCloser func()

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
	var (
		picker       *loadbalance.Chain
		resolver     discovery.Resolver
		seedAddr     string
		openEndpoint func(addr string) (*sql.DB, error)
	)
	if useDiscovery {
		backend, _ := runtime.Directory.Get(c.Discovery)
		if backend == nil {
			return gormcore.Spec{}, errutil.Explain(nil, "gorm mysql: instance routes by service-name but cites discovery backend %q, which names no bean", c.Discovery)
		}
		picker, resolver, err = c.NewPickPool(ctx, backend, service, runtime.LoadBalance)
		if err != nil {
			log.Error(ctx, log.TagAppDef, err, "gorm mysql build discovery chain failed")
			if tlsCloser != nil {
				tlsCloser()
			}
			return gormcore.Spec{}, err
		}
		seedAddr, err = gormcore.SeedEndpoint(ctx, resolver, "gorm mysql", c.ServiceName)
		if err != nil {
			if tlsCloser != nil {
				tlsCloser()
			}
			return gormcore.Spec{}, err
		}

		// Open gorm over the seed endpoint: gorm's Initialize runs SELECT VERSION()
		// and its automatic ping dials, so the seed must be a live node. Every
		// governed round is then routed to that round's picked peer instead.
		dc := c
		dc.Network = "tcp"
		dc.Addr = seedAddr
		dsn = dc.DSN()
		parsed, perr := mysql.ParseDSN(dsn)
		if perr != nil {
			if tlsCloser != nil {
				tlsCloser()
			}
			return gormcore.Spec{}, errutil.Explain(perr, "gorm mysql: parse seed DSN")
		}
		nd := &net.Dialer{}
		openEndpoint = func(addr string) (*sql.DB, error) {
			cfg := *parsed
			cfg.Net = "tcp"
			cfg.Addr = addr
			cfg.DialFunc = func(dctx context.Context, network, daddr string) (net.Conn, error) {
				dctx, cancel := gormcore.RoundConnectTimeout(dctx)
				defer cancel()
				return nd.DialContext(dctx, network, daddr)
			}
			connector, cerr := mysql.NewConnector(&cfg)
			if cerr != nil {
				return nil, cerr
			}
			return sql.OpenDB(connector), nil
		}
	}

	closers := []func(){}
	if tlsCloser != nil {
		closers = append(closers, tlsCloser)
	}
	return gormcore.Spec{
		Dialector:    gormmysql.Open(dsn),
		Picker:       picker,
		OpenEndpoint: openEndpoint,
		SeedAddr:     seedAddr,
		Resolver:     resolver,
		Pool:         c.Pool(),
		Service:      service,
		Closers:      closers,
	}, nil
}
