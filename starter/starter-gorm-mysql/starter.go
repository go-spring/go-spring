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
	"go-spring.org/cloud/governance/capability/label"
	"go-spring.org/cloud/governance/dataplane/outbound"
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
// build → [gormcore.Open] (open, observe, governance) and the startup ping in
// newClient — is shared in starter-gorm.
func init() {
	// Component declares what this starter contributes: the mysql share of the
	// "spring.gorm" capability family.
	starter.Component("gorm-mysql",
		starter.Kind("gorm"),
		starter.Claims("${spring.gorm}", "mysql"),
		starter.Config[Config](),
	)
	// The bundled driver is a DEFAULT bean, not a nil fallback: it is
	// registered unconditionally, and an entry picks another Driver by naming
	// its bean in the ${driver} key.
	gs.Provide(func() Driver { return DefaultDriver{} }).Name("DefaultDriver")

	gs.Module(gs.OnProperty("spring.gorm"), func(ctx context.Context, r gs.BeanProvider, p flatten.Storage) error {
		// Register one client per entry whose backend names mysql. The family
		// prefix names the capability, so the implementation is a value of the
		// entry and the bean is named by the instance alone.
		claimed, err := conf.BindByBackend[Config](p, "${spring.gorm}", "mysql")
		if err != nil {
			return err
		}
		for name, c := range claimed {
			r.Provide(newClient, gs.ContextArg(),
				gs.ValueArg(name),
				gs.ValueArg(c),
				gs.TagArg(c.Driver),
			).Name(name).Destroy((*gormcore.DB).Close)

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

// newClient is the gs entry for one configured instance: it dispatches to the
// Driver bean the entry's ${driver} key selects (the bundled DefaultDriver
// when unset), then runs the opt-in startup ping on the assembled DB.
func newClient(ctx context.Context, name string, c Config, d Driver, runtime *outbound.Runtime) (*gormcore.DB, error) {
	db, err := d.CreateClient(ctx, name, c, runtime)
	if err != nil {
		return nil, err
	}
	if c.Ping {
		if err := gormcore.StartupPing(ctx, db, c.PingTimeout); err != nil {
			_ = db.Close()
			return nil, errutil.Explain(err, "failed to create gorm client")
		}
	}
	return db, nil
}

// build constructs the driver-specific dialector for a Config, handling TLS and
// service-discovery routing, and returns the Spec [DefaultDriver.CreateClient] hands to [gormcore.Open].
//
// When in-process discovery applies (a service name is set and the process is
// not in mesh mode), the client is opened over the first live endpoint and armed
// with a per-endpoint opener: gormcore routes every governed round to the pool of
// the peer that round picked, so a retry lands on another node and a republished
// endpoint set takes effect without a restart. In mesh mode a sidecar owns
// discovery+LB, so the configured Addr is used as-is. When c.ServiceName is
// empty this is a plain Addr dial, unchanged from before.
func build(ctx context.Context, c Config, runtime *outbound.Runtime) (gormcore.Spec, error) {

	// Mesh mode wins over a configured service-name: the sidecar owns
	// discovery+LB, so the configured Addr is dialed as-is.
	useDiscovery := runtime.UsesDiscovery(c.ServiceName)

	// When in-process discovery owns the address, a configured addr can never
	// take effect — say so instead of dropping it silently. (In mesh mode the
	// sidecar owns discovery, so it is the service-name that is ignored; that
	// is the documented, shared-config case and stays quiet.)
	if useDiscovery && c.Addr != "" {
		log.Warn(ctx, log.TagAppDef, "gorm mysql: addr is ignored for an instance with a service-name: the address is resolved via service discovery",
			log.String("addr", c.Addr),
			log.String("service_name", c.ServiceName))
	}

	log.Debug(ctx, log.TagAppDef, "creating gorm mysql client", func() []log.Field {
		return []log.Field{log.String("addr", c.Addr), log.String("db", c.DB)}
	})

	// Resolve the TLS DSN parameter. The shared TLS builder returns a fully
	// materialized *tls.Config when TLS is enabled (empty CAFile falls back to
	// the host's system root set; ServerName/InsecureSkipVerify honored), or
	// (nil, nil) when disabled. The config is registered with the driver under
	// a unique name, further down; the DSN refers to it as tls=<name>.
	tlsCfg, err := c.TLS.BuildClient()
	if err != nil {
		log.Error(ctx, log.TagAppDef, err, "gorm mysql build TLS failed")
		return gormcore.Spec{}, errutil.Explain(err, "gorm-mysql: build TLS")
	}
	var tlsName string
	if tlsCfg != nil {
		tlsName = fmt.Sprintf("gstls_%d", tlsSeq.Add(1))
		c.tlsParam = tlsName
	}

	dsn := c.DSN()

	service := label.ServiceLabel("gorm:mysql", c.ServiceName, c.Addr)
	var disc *gormcore.Discovery
	if useDiscovery {
		picker, resolver, err := c.NewPickPool(ctx, runtime, service)
		if err != nil {
			log.Error(ctx, log.TagAppDef, err, "gorm mysql build discovery chain failed")
			return gormcore.Spec{}, err
		}
		seedAddr, err := gormcore.SeedEndpoint(ctx, resolver, "gorm mysql", c.ServiceName)
		if err != nil {
			return gormcore.Spec{}, err
		}
		disc = &gormcore.Discovery{Picker: picker, Resolver: resolver, SeedAddr: seedAddr}

		// Open gorm over the seed endpoint: nothing is queried at construction (the
		// automatic ping is disabled and the version probe is skipped), so the seed
		// pool is only the fallback. Every governed round is routed to that round's
		// picked peer instead.
		dc := c
		dc.Network = "tcp"
		dc.Addr = seedAddr
		dsn = dc.DSN()
	}

	// Register the TLS config now that the steps above have succeeded. The
	// driver's registry is process-wide, so a build that fails after this
	// point has to undo it. Parsing the seed DSN is the one such step, and it
	// does need the registration: it resolves the name in the DSN. The DSN is
	// parsed once more inside gormmysql.Open, which takes only the string, so
	// the parsed config cannot be handed to it instead.
	if tlsCfg != nil {
		if err := mysql.RegisterTLSConfig(tlsName, tlsCfg); err != nil {
			return gormcore.Spec{}, err
		}
	}

	var parsed *mysql.Config
	if useDiscovery {
		var perr error
		parsed, perr = mysql.ParseDSN(dsn)
		if perr != nil {
			// Deregistering a name that was never registered does nothing.
			mysql.DeregisterTLSConfig(tlsName)
			return gormcore.Spec{}, errutil.Explain(perr, "gorm mysql: parse seed DSN")
		}
		nd := &net.Dialer{}
		disc.OpenEndpoint = func(addr string) (*sql.DB, error) {
			host, _, herr := net.SplitHostPort(addr)
			if herr != nil {
				return nil, errutil.Explain(herr, "gorm mysql: endpoint %q", addr)
			}
			cfg := *parsed
			cfg.Net = "tcp"
			cfg.Addr = addr
			// The parsed DSN's TLS config carries the seed host in ServerName;
			// unless tls.server-name was named explicitly, verify each endpoint
			// against its own host.
			if cfg.TLS != nil && c.TLS.ServerName == "" {
				tc := cfg.TLS.Clone()
				tc.ServerName = host
				cfg.TLS = tc
			}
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
	if tlsCfg != nil {
		closers = append(closers, func() { mysql.DeregisterTLSConfig(tlsName) })
	}
	return gormcore.Spec{
		RetryWrites: c.RetryWrites,
		Engine: "mysql",
		// SkipInitializeWithVersion: the driver's SELECT VERSION() probe would
		// connect at construction even when ping=false. The migrator flags that
		// probe sets for MariaDB/old MySQL are not applied; a deployment that
		// needs them supplies its own Driver bean.
		Dialector: gormmysql.New(gormmysql.Config{DSN: dsn, SkipInitializeWithVersion: true}),
		Discovery: disc,
		Pool:      c.Pool(),
		Service:   service,
		Closers:   closers,
	}, nil
}
