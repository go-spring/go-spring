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

// Package StarterGormSQLite is the gorm+sqlite dialect starter. It registers one
// gorm client per "spring.gorm" entry whose backend is sqlite — the gs.Module
// block below is that registration, written out here so a reader sees the beans
// this starter contributes — with the shared open/pool/observe/resilience
// scaffolding provided by go-spring.org/starter-gorm. The SQLite-specific piece
// — the Config + DSN — lives here; SQLite is an in-process database, so there is
// no TLS or service discovery to wire.
package StarterGormSQLite

import (
	"context"

	gormsqlite "github.com/glebarez/sqlite"
	"go-spring.org/cloud/actuator/health"
	"go-spring.org/cloud/governance/capability/label"
	"go-spring.org/cloud/governance/dataplane/outbound"
	"go-spring.org/spring/conf"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/starter"
	gormcore "go-spring.org/starter-gorm"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/flatten"
)

// The registration below is written out per dialect starter rather than shared
// through a helper, so a reader of this file sees exactly which beans it
// contributes: one *DB named after its entry plus a paired health.Indicator, per
// "spring.gorm" entry whose backend is sqlite. The construction those beans
// run — build → [gormcore.NewDB] (open, observe, governance, startup ping) — is
// shared in starter-gorm.
func init() {
	// Component declares what this starter contributes: the sqlite share of the
	// "spring.gorm" capability family.
	starter.Component("gorm-sqlite",
		starter.Kind("gorm"),
		starter.Claims("${spring.gorm}", "sqlite"),
		starter.Config[Config](),
	)
	// The bundled driver is a DEFAULT bean, not a nil fallback: it is
	// registered unconditionally, and an entry picks another Driver by naming
	// its bean in the ${driver} key.
	gs.Provide(func() Driver { return DefaultDriver{} }).Name("DefaultDriver")

	gs.Module(gs.OnProperty("spring.gorm"), func(ctx context.Context, r gs.BeanProvider, p flatten.Storage) error {
		// Register one client per entry whose backend names sqlite. The family
		// prefix names the capability, so the implementation is a value of the
		// entry and the bean is named by the instance alone.
		claimed, err := conf.BindByBackend[Config](p, "${spring.gorm}", "sqlite")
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
					return gormcore.NewClientHealth("gorm:sqlite:", name, w)
				}, gs.TagArg(name)).Name("gorm:sqlite:" + name)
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

// build constructs the driver-specific dialector for a Config. SQLite needs no
// TLS registration (no transport) and no discovery dialer (the "server" is a
// file path), so the Spec carries only the dialector and pool settings; the
// runtime argument — shared by every dialect's build signature so the wiring can
// hand them all the same bundle — is ignored, since there is no candidate set to
// select from.
func build(ctx context.Context, c Config, _ *outbound.Runtime) (gormcore.Spec, error) {
	return gormcore.Spec{
		Engine:    "sqlite",
		Dialector: gormsqlite.Open(c.DSN()),
		Pool:      c.Pool(),
		Service:   label.ServiceLabel("gorm:sqlite", c.File),
	}, nil
}
