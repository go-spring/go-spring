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

// Package StarterGormSQLServer is the gorm+sqlserver dialect starter. It
// registers one gorm client per "spring.gorm" entry whose backend is sqlserver
// — the gs.Module block below is that registration, written out here so a
// reader sees the beans this starter contributes — with the shared
// open/pool/observe/resilience scaffolding provided by
// go-spring.org/starter-gorm. The SQL Server-specific pieces — the Config + DSN
// and the service-discovery dialer — live here.
package StarterGormSQLServer

import (
	"context"
	"database/sql"
	"net"
	"strconv"
	"strings"

	mssql "github.com/microsoft/go-mssqldb"
	"github.com/microsoft/go-mssqldb/msdsn"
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
	"gorm.io/driver/sqlserver"
	"gorm.io/gorm"
)

// The registration below is written out per dialect starter rather than shared
// through a helper, so a reader of this file sees exactly which beans it
// contributes: one *DB named after its entry plus a paired health.Indicator, per
// "spring.gorm" entry whose backend is sqlserver. The construction those beans
// run — build → [gormcore.Open] (open, observe, governance) and the startup ping in
// newClient — is shared in starter-gorm.
func init() {
	// Component declares what this starter contributes: the sqlserver share of
	// the "spring.gorm" capability family.
	starter.Component("gorm-sqlserver",
		starter.Kind("gorm"),
		starter.Claims("${spring.gorm}", "sqlserver"),
		starter.Config[Config](),
	)
	// The bundled driver is a DEFAULT bean, not a nil fallback: it is
	// registered unconditionally, and an entry picks another Driver by naming
	// its bean in the ${driver} key.
	gs.Provide(func() Driver { return DefaultDriver{} }).Name("DefaultDriver")

	gs.Module(gs.OnProperty("spring.gorm"), func(ctx context.Context, r gs.BeanProvider, p flatten.Storage) error {
		// Register one client per entry whose backend names sqlserver. The
		// family prefix names the capability, so the implementation is a value
		// of the entry and the bean is named by the instance alone.
		claimed, err := conf.BindByBackend[Config](p, "${spring.gorm}", "sqlserver")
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
					return gormcore.NewClientHealth("gorm:sqlserver:", name, w)
				}, gs.TagArg(name)).Name("gorm:sqlserver:" + name)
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

	// When in-process discovery owns the address, a configured host can never
	// take effect — say so instead of dropping it silently. (In mesh mode the
	// sidecar owns discovery, so it is the service-name that is ignored; that
	// is the documented, shared-config case and stays quiet.)
	if runtime.UsesDiscovery(c.ServiceName) && c.Host != "" {
		log.Warn(ctx, log.TagAppDef, "gorm sqlserver: host is ignored for an instance with a service-name: the address is resolved via service discovery",
			log.String("host", c.Host),
			log.String("service_name", c.ServiceName))
	}

	log.Debug(ctx, log.TagAppDef, "creating gorm sqlserver client", func() []log.Field {
		return []log.Field{log.String("host", c.Host), log.String("db", c.DB)}
	})

	labelAddr := c.Host
	if labelAddr != "" && !strings.HasPrefix(labelAddr, "/") {
		labelAddr = net.JoinHostPort(labelAddr, c.Port)
	}
	service := label.ServiceLabel("gorm:sqlserver", c.ServiceName, labelAddr)

	var (
		dialector gorm.Dialector
		disc      *gormcore.Discovery
	)

	// Mesh mode wins over a configured service-name: the sidecar owns
	// discovery+LB, so the configured Host is used as-is and no pool is built.
	if runtime.UsesDiscovery(c.ServiceName) {
		lb, ld, err := c.NewPickPool(ctx, runtime, service)
		if err != nil {
			log.Error(ctx, log.TagAppDef, err, "gorm sqlserver build discovery resolver failed")
			return gormcore.Spec{}, err
		}
		seedAddr, err := gormcore.SeedEndpoint(ctx, ld, "gorm sqlserver", c.ServiceName)
		if err != nil {
			return gormcore.Spec{}, err
		}
		disc = &gormcore.Discovery{Picker: lb, Resolver: ld, SeedAddr: seedAddr}
		host, port, err := net.SplitHostPort(seedAddr)
		if err != nil {
			return gormcore.Spec{}, errutil.Explain(err, "gorm sqlserver: seed endpoint %q", seedAddr)
		}
		dc := c
		dc.Host, dc.Port = host, port
		msCfg, err := msdsn.Parse(dc.DSN())
		if err != nil {
			log.Error(ctx, log.TagAppDef, err, "gorm sqlserver parse DSN failed")
			return gormcore.Spec{}, err
		}
		connector := mssql.NewConnectorConfig(msCfg)
		connector.Dialer = roundDialer{}
		disc.OpenEndpoint = func(addr string) (*sql.DB, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, errutil.Explain(err, "gorm sqlserver: endpoint %q", addr)
			}
			p, err := strconv.ParseUint(port, 10, 64)
			if err != nil {
				return nil, errutil.Explain(err, "gorm sqlserver: endpoint %q", addr)
			}
			epCfg := msCfg
			epCfg.Host = host
			epCfg.Port = p
			// The parsed DSN pins TLSConfig.ServerName to the seed host; when the
			// user did not name tls.server-name, verify each endpoint's certificate
			// against that endpoint's own host.
			if !msCfg.HostInCertificateProvided && epCfg.TLSConfig != nil {
				tc := epCfg.TLSConfig.Clone()
				tc.ServerName = host
				epCfg.TLSConfig = tc
			}
			epConnector := mssql.NewConnectorConfig(epCfg)
			epConnector.Dialer = roundDialer{}
			return sql.OpenDB(epConnector), nil
		}
		dialector = sqlserver.New(sqlserver.Config{Conn: sql.OpenDB(connector)})
	} else {
		dialector = sqlserver.Open(c.DSN())
	}

	return gormcore.Spec{
		RetryWrites: c.RetryWrites,
		Engine:      "microsoft.sql_server",
		Dialector:   dialector,
		Discovery:   disc,
		Pool:        c.Pool(),
		Service:     service,
	}, nil
}

// roundDialer is mssql's Dialer: the address comes from the per-endpoint pool,
// so this only carries the round's connect budget onto the dial.
type roundDialer struct{}

func (roundDialer) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	ctx, cancel := gormcore.RoundConnectTimeout(ctx)
	defer cancel()
	nd := &net.Dialer{}
	return nd.DialContext(ctx, network, addr)
}
