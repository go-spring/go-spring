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

// Package StarterGormPostgreSQL is the gorm+postgresql dialect starter. It
// registers one gorm client per "spring.gorm" entry whose backend is postgresql —
// the gs.Module block below is that registration, written out here so a reader
// sees the beans this starter contributes — with the shared
// open/pool/observe/resilience scaffolding provided by
// go-spring.org/starter-gorm. The PostgreSQL-specific pieces — the Config + DSN
// and the service-discovery dialer — live here.
package StarterGormPostgreSQL

import (
	"context"
	"crypto/tls"
	"database/sql"
	"net"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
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
	"gorm.io/driver/postgres"
)

// The registration below is written out per dialect starter rather than shared
// through a helper, so a reader of this file sees exactly which beans it
// contributes: one *DB named after its entry plus a paired health.Indicator, per
// "spring.gorm" entry whose backend is postgresql. The construction those beans
// run — build → [gormcore.Open] (open, observe, governance) and the startup ping in
// newClient — is shared in starter-gorm.
func init() {
	// Component declares what this starter contributes: the postgresql share of
	// the "spring.gorm" capability family.
	starter.Component("gorm-postgresql",
		starter.Kind("gorm"),
		starter.Claims("${spring.gorm}", "postgresql"),
		starter.Config[Config](),
	)
	// The bundled driver is a DEFAULT bean, not a nil fallback: it is
	// registered unconditionally, and an entry picks another Driver by naming
	// its bean in the ${driver} key.
	gs.Provide(func() Driver { return DefaultDriver{} }).Name("DefaultDriver")

	gs.Module(gs.OnProperty("spring.gorm"), func(ctx context.Context, r gs.BeanProvider, p flatten.Storage) error {
		// Register one client per entry whose backend names postgresql. The family
		// prefix names the capability, so the implementation is a value of the
		// entry and the bean is named by the instance alone.
		claimed, err := conf.BindByBackend[Config](p, "${spring.gorm}", "postgresql")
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
					return gormcore.NewClientHealth("gorm:postgresql:", name, w)
				}, gs.TagArg(name)).Name("gorm:postgresql:" + name)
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
	if c.Ping {
		if err := gormcore.StartupPing(ctx, db, c.PingTimeout); err != nil {
			_ = db.Close()
			return nil, errutil.Explain(err, "failed to create gorm client")
		}
	}
	return db, nil
}

// build constructs the driver-specific dialector for a Config, handling service
// discovery, and returns the Spec [DefaultDriver.CreateClient] hands to [gormcore.Open].
//
// When in-process discovery applies (a service name is set and the process is
// not in mesh mode), the client is opened over the first live endpoint and armed
// with a per-endpoint opener: gormcore routes every governed round to the pool of
// the peer that round picked, so a retry lands on another node and a republished
// endpoint set takes effect without a restart. In mesh mode a sidecar owns
// discovery+LB, so the configured Host is used as-is. When c.ServiceName is
// empty this is a plain DSN dial, unchanged from before.
func build(ctx context.Context, c Config, runtime *outbound.Runtime) (gormcore.Spec, error) {

	useDiscovery := runtime.UsesDiscovery(c.ServiceName)

	// When in-process discovery owns the address, a configured host can never
	// take effect — say so instead of dropping it silently. (In mesh mode the
	// sidecar owns discovery, so it is the service-name that is ignored; that
	// is the documented, shared-config case and stays quiet.)
	if useDiscovery && c.Host != "" {
		log.Warn(ctx, log.TagAppDef, "gorm postgresql: host is ignored for an instance with a service-name: the address is resolved via service discovery",
			log.String("host", c.Host),
			log.String("service_name", c.ServiceName))
	}

	log.Debug(ctx, log.TagAppDef, "creating gorm postgresql client", func() []log.Field {
		return []log.Field{log.String("host", c.Host), log.String("db", c.DB)}
	})

	labelAddr := c.Host
	if labelAddr != "" && !strings.HasPrefix(labelAddr, "/") {
		labelAddr = net.JoinHostPort(labelAddr, c.Port)
	}
	service := label.ServiceLabel("gorm:postgresql", c.ServiceName, labelAddr)

	// Mesh mode wins over a configured service-name: the sidecar owns
	// discovery+LB, so the configured Host is used as-is and no pool is built.
	var disc *gormcore.Discovery
	dc := c
	if useDiscovery {
		picker, resolver, err := c.NewPickPool(ctx, runtime, service)
		if err != nil {
			log.Error(ctx, log.TagAppDef, err, "gorm postgresql build discovery resolver failed")
			return gormcore.Spec{}, err
		}
		seedAddr, err := gormcore.SeedEndpoint(ctx, resolver, "gorm postgresql", c.ServiceName)
		if err != nil {
			return gormcore.Spec{}, err
		}
		disc = &gormcore.Discovery{Picker: picker, Resolver: resolver, SeedAddr: seedAddr}
		host, port, err := net.SplitHostPort(seedAddr)
		if err != nil {
			return gormcore.Spec{}, errutil.Explain(err, "gorm postgresql: seed endpoint %q", seedAddr)
		}
		dc.Host, dc.Port = host, port
	}

	// Always go through a parsed pgx config: it validates the DSN once at
	// startup and gives one injection point for TLS and per-endpoint dialing.
	pgxCfg, err := pgx.ParseConfig(dc.DSN())
	if err != nil {
		log.Error(ctx, log.TagAppDef, err, "gorm postgresql parse pgx config failed")
		return gormcore.Spec{}, err
	}
	if c.TLS.Enabled {
		tlsCfg, terr := c.TLS.BuildClient()
		if terr != nil {
			log.Error(ctx, log.TagAppDef, terr, "gorm postgresql build TLS failed")
			return gormcore.Spec{}, errutil.Explain(terr, "gorm postgresql: build TLS")
		}
		// Merge the tls.* fields into the TLSConfig pgx parsed from sslmode,
		// instead of replacing it wholesale: the parsed config carries the
		// checks pgx derives from sslmode, and only fields the tls block actually
		// configures override them.
		if pgxCfg.TLSConfig == nil {
			pgxCfg.TLSConfig = &tls.Config{}
		}
		if tlsCfg.RootCAs != nil {
			pgxCfg.TLSConfig.RootCAs = tlsCfg.RootCAs
		}
		if len(tlsCfg.Certificates) > 0 {
			pgxCfg.TLSConfig.Certificates = tlsCfg.Certificates
		}
		if tlsCfg.InsecureSkipVerify {
			pgxCfg.TLSConfig.InsecureSkipVerify = true
		}
		if tlsCfg.ServerName != "" {
			pgxCfg.TLSConfig.ServerName = tlsCfg.ServerName
		}
		if pgxCfg.TLSConfig.ServerName == "" {
			pgxCfg.TLSConfig.ServerName = dc.Host
		}
	}
	explicitServerName := c.TLS.ServerName != ""
	if disc != nil {
		// Every per-endpoint pool dials on its own, so the round's connect budget
		// rides the dial context rather than a shared DialFunc that re-picks.
		pgxCfg.DialFunc = dialInRound
		disc.OpenEndpoint = func(addr string) (*sql.DB, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, errutil.Explain(err, "gorm postgresql: endpoint %q", addr)
			}
			p, err := strconv.ParseUint(port, 10, 16)
			if err != nil {
				return nil, errutil.Explain(err, "gorm postgresql: endpoint %q", addr)
			}
			cfg := pgxCfg.Copy()
			cfg.Host = host
			cfg.Port = uint16(p)
			// sslmode=allow/prefer fallbacks carry their own host/port (and TLS
			// config) parsed from the seed: point them at the same endpoint so a
			// fallback never dials the seed host.
			for _, fb := range cfg.Fallbacks {
				fb.Host = host
				fb.Port = uint16(p)
				if fb.TLSConfig != nil && !explicitServerName {
					fb.TLSConfig.ServerName = host
				}
			}
			if cfg.TLSConfig != nil && !explicitServerName {
				cfg.TLSConfig.ServerName = host
			}
			return stdlib.OpenDB(*cfg), nil
		}
	}
	dialector := postgres.New(postgres.Config{Conn: stdlib.OpenDB(*pgxCfg)})
	return gormcore.Spec{
		RetryWrites: c.RetryWrites,
		Engine:    "postgresql",
		Dialector: dialector,
		Discovery: disc,
		Pool:      c.Pool(),
		Service:   service,
	}, nil
}

// dialInRound dials the address pgx hands it under the round's connect budget.
func dialInRound(ctx context.Context, network, addr string) (net.Conn, error) {
	ctx, cancel := gormcore.RoundConnectTimeout(ctx)
	defer cancel()
	nd := &net.Dialer{}
	return nd.DialContext(ctx, network, addr)
}
