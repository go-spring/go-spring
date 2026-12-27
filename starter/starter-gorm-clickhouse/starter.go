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

// Package StarterGormClickHouse is the gorm+clickhouse dialect starter. It
// registers one gorm client per "spring.gorm" entry whose backend is clickhouse
// — the gs.Module block below is that registration, written out here so a
// reader sees the beans this starter contributes — with the shared
// open/pool/observe/resilience scaffolding provided by
// go-spring.org/starter-gorm. The ClickHouse-specific pieces — the Config +
// DSN, TLS and the service-discovery dialer — live here.
package StarterGormClickHouse

import (
	"context"
	"database/sql"
	"net"

	ch "github.com/ClickHouse/clickhouse-go/v2"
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
	"gorm.io/driver/clickhouse"
	"gorm.io/gorm"
)

// The registration below is written out per dialect starter rather than shared
// through a helper, so a reader of this file sees exactly which beans it
// contributes: one *DB named after its entry plus a paired health.Indicator, per
// "spring.gorm" entry whose backend is clickhouse. The construction those beans
// run — build → [gormcore.NewDB] (open, observe, governance, startup ping) — is
// shared in starter-gorm.
func init() {
	// Component declares what this starter contributes: the clickhouse share of
	// the "spring.gorm" capability family.
	starter.Component("gorm-clickhouse",
		starter.Kind("gorm"),
		starter.Claims("${spring.gorm}", "clickhouse"),
		starter.Config[Config](),
	)
	// The bundled driver is a DEFAULT bean, not a nil fallback: it is
	// registered unconditionally, and an entry picks another Driver by naming
	// its bean in the ${driver} key.
	gs.Provide(func() Driver { return DefaultDriver{} }).Name("DefaultDriver")

	gs.Module(gs.OnProperty("spring.gorm"), func(ctx context.Context, r gs.BeanProvider, p flatten.Storage) error {
		// Register one client per entry whose backend names clickhouse. The
		// family prefix names the capability, so the implementation is a value
		// of the entry and the bean is named by the instance alone.
		claimed, err := conf.BindByBackend[Config](p, "${spring.gorm}", "clickhouse")
		if err != nil {
			return err
		}
		for name, c := range claimed {
			r.Provide(newClient, gs.IndexArg(0, gs.ContextArg()),
				gs.IndexArg(1, gs.ValueArg(name)),
				gs.IndexArg(2, gs.ValueArg(c)),
				gs.IndexArg(3, gs.TagArg(c.Driver)),
			).Name(name).Destroy((*gormcore.DB).Destroy)

			// Contribute a health indicator for this instance unless the user
			// disabled it (health=false), injecting the bean just registered above
			// by name.
			if c.Health {
				r.Provide(func(w *gormcore.DB) *health.Indicator {
					return gormcore.NewClientHealth("gorm:clickhouse:", name, w)
				}, gs.TagArg(name)).Name("gorm:clickhouse:" + name)
			}
		}
		return nil
	})
}

// newClient is the gs entry for one configured instance: it dispatches to the
// Driver bean the entry's ${driver} key selects (the bundled DefaultDriver
// when unset), then runs the opt-in startup ping on the assembled DB.
func newClient(ctx context.Context, name string, c Config, d Driver, runtime *outbound.Runtime) (*gormcore.DB, error) {
	db, err := d.CreateClient(ctx, name, c, runtime)
	if err != nil {
		return nil, err
	}
	if db == nil {
		return nil, errutil.Explain(nil, "gorm: driver %s returned a nil db", name)
	}
	if c.Ping {
		if err := gormcore.StartupPing(ctx, db, c.PingTimeout); err != nil {
			_ = db.Destroy()
			return nil, errutil.Explain(err, "failed to create gorm client")
		}
	}
	return db, nil
}

// build constructs the driver-specific dialector for a Config, handling TLS and
// service discovery, and returns the Spec [gormcore.NewDB] assembles.
//
// When in-process discovery applies (a service name is set and the process is
// not in mesh mode), the client is opened over the first live endpoint and armed
// with a per-endpoint opener: gormcore routes every governed round to the pool of
// the peer that round picked, so a retry lands on another node and a republished
// endpoint set takes effect without a restart. In mesh mode a sidecar owns
// discovery+LB, so the configured Addr is used as-is. When c.ServiceName is
// empty this is a plain DSN dial, unchanged from before.
func build(ctx context.Context, c Config, runtime *outbound.Runtime) (gormcore.Spec, error) {
	if c.Addr == "" && c.ServiceName == "" {
		return gormcore.Spec{}, errutil.Explain(nil, "gorm clickhouse: one of addr or service-name must be set")
	}

	// When in-process discovery owns the address, a configured addr can never
	// take effect — say so instead of dropping it silently. (In mesh mode the
	// sidecar owns discovery, so it is the service-name that is ignored; that
	// is the documented, shared-config case and stays quiet.)
	if runtime.UsesDiscovery(c.ServiceName) && c.Addr != "" {
		log.Warn(ctx, log.TagAppDef, "gorm clickhouse: addr is ignored for an instance with a service-name: the address is resolved via service discovery",
			log.String("addr", c.Addr),
			log.String("service_name", c.ServiceName))
	}

	log.Debug(ctx, log.TagAppDef, "creating gorm clickhouse client", func() []log.Field {
		return []log.Field{log.String("addr", c.Addr), log.String("db", c.DB)}
	})

	service := label.ServiceLabel("gorm:clickhouse", c.ServiceName, c.Addr)

	// The native driver (ch.OpenDB) is required whenever we must inject a custom
	// TLS config or a discovery-backed dialer, neither of which the URL-style DSN
	// can express. Otherwise the plain DSN path stays as before. Mesh mode wins
	// over a configured service-name (the sidecar owns discovery+LB) but may
	// still need native for TLS.
	useDiscovery := runtime.UsesDiscovery(c.ServiceName)
	var picker *loadbalance.Chain

	var (
		dialector gorm.Dialector = clickhouse.New(clickhouse.Config{
			DSN:                       c.DSN(),
			SkipInitializeWithVersion: true,
		})
		resolver     discovery.Resolver
		seedAddr     string
		openEndpoint func(addr string) (*sql.DB, error)
	)

	// Both dialector paths skip the driver's construction-time SELECT version()
	// probe, so ping=false does not connect (see GormConfig's DisableAutomaticPing).
	useNative := useDiscovery || c.TLS.Enabled
	if useNative {
		seedAddr = c.Addr
		if useDiscovery {
			lb, ld, derr := c.NewPickPool(ctx, runtime, service)
			if derr != nil {
				log.Error(ctx, log.TagAppDef, derr, "gorm clickhouse build discovery resolver failed")
				return gormcore.Spec{}, derr
			}
			picker, resolver = lb, ld
			seedAddr, derr = gormcore.SeedEndpoint(ctx, resolver, "gorm clickhouse", c.ServiceName)
			if derr != nil {
				return gormcore.Spec{}, derr
			}
		}
		opts := &ch.Options{
			Addr: []string{seedAddr},
			Auth: ch.Auth{
				Database: c.DB,
				Username: c.User,
				Password: c.Password,
			},
			DialTimeout: c.DialTimeout,
			ReadTimeout: c.ReadTimeout,
		}
		if c.TLS.Enabled {
			tlsCfg, terr := c.TLS.BuildClient()
			if terr != nil {
				log.Error(ctx, log.TagAppDef, terr, "gorm clickhouse build TLS failed")
				return gormcore.Spec{}, errutil.Explain(terr, "gorm-clickhouse: build TLS")
			}
			opts.TLS = tlsCfg
		}
		if useDiscovery {
			// ch.Options.DialContext is 2-arg: func(ctx, addr string) (net.Conn, error).
			// The address is fixed by the per-endpoint pool; this hook only carries
			// the round's connect budget onto the dial.
			opts.DialContext = func(ctx context.Context, addr string) (net.Conn, error) {
				ctx, cancel := gormcore.RoundConnectTimeout(ctx)
				defer cancel()
				nd := &net.Dialer{}
				return nd.DialContext(ctx, "tcp", addr)
			}
			openEndpoint = func(addr string) (*sql.DB, error) {
				o := *opts
				o.Addr = []string{addr}
				return ch.OpenDB(&o), nil
			}
		}
		dialector = clickhouse.New(clickhouse.Config{Conn: ch.OpenDB(opts), SkipInitializeWithVersion: true})
	}

	return gormcore.Spec{
		Engine:       "clickhouse",
		Dialector:    dialector,
		Picker:       picker,
		OpenEndpoint: openEndpoint,
		SeedAddr:     seedAddr,
		Resolver:     resolver,
		Pool:         c.Pool(),
		Service:      service,
	}, nil
}
