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

// Package StarterTransactionSeataGorm contributes gorm clients whose MySQL
// statements participate in Seata AT global transactions. Each entry under
// "spring.transaction.seata.datasource" becomes one *gormcore.DB — the same
// governed bean starter-gorm-mysql produces (observe plugin, resilience
// callbacks, health, Destroy) — opened on seata-go's seata-at-mysql driver,
// which captures before-images, writes undo logs and registers a branch with
// the TC on local commit whenever the statement's context carries a Seata XID.
//
// AT mode is the one Seata mode that needs this starter: the interception is
// in the SQL driver, so the datasource must be opened here rather than through
// starter-gorm-mysql. TCC and Saga participants use their ordinary datasources
// and only need starter-transaction-seata. MySQL only — seata-go's AT driver
// wraps go-sql-driver/mysql.
//
// It imports starter-transaction-seata, so a blank import of this package
// registers the Seata client (and its configuration keys) as well:
//
//	import _ "go-spring.org/starter-transaction-seata-gorm"
//
// and bracket the writes in a global transaction, passing the context gorm's
// way:
//
//	err := tm.WithGlobalTx(ctx, &tm.GtxConfig{Name: "PlaceOrder", Timeout: time.Minute}, func(ctx context.Context) error {
//		return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error { ... })
//	})
//
// A statement inside a global transaction is never retried by the governance
// layer: its local commit has already registered a branch, and a repeat would
// register a second one for the same effect. Outside a global transaction the
// label's retry policy applies as for any gorm client.
//
// The TC must be reachable when the datasource is constructed: seata-go
// registers every AT datasource with the TC on open, and a refused or
// unreachable registration fails the bean — and so startup — rather than
// leaving a datasource whose branches the coordinator does not know about.
package StarterTransactionSeataGorm

import (
	"context"
	stdsql "database/sql"

	seatasql "github.com/seata/seata-go/pkg/datasource/sql"
	"github.com/seata/seata-go/pkg/tm"
	"go-spring.org/cloud/actuator/health"
	"go-spring.org/cloud/governance/capability/label"
	"go-spring.org/cloud/governance/dataplane/outbound"
	"go-spring.org/log"
	"go-spring.org/spring/conf"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/starter"
	gormcore "go-spring.org/starter-gorm"
	seataclient "go-spring.org/starter-transaction-seata"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/flatten"
	gormmysql "gorm.io/driver/mysql"
)

// The registration is written out per starter rather than shared through a
// helper, so a reader of this file sees exactly which beans it contributes:
// one *gormcore.DB named "seata.<entry>" plus a paired health.Indicator, per
// entry under spring.transaction.seata.datasource.
func init() {
	// Component declares what this starter contributes.
	starter.Component("transaction-seata-gorm",
		starter.Kind("transaction"),
		starter.Claims("${spring.transaction.seata.datasource}", ""),
		starter.Config[Config](),
	)
	gs.Module(gs.OnProperty("spring.transaction.seata.datasource"), func(ctx context.Context, r gs.BeanProvider, p flatten.Storage) error {
		// One datasource per entry; the starter's prefix already names the
		// mode, so every entry is an instance and no backend discriminator is
		// needed.
		return conf.BindEach(p, "${spring.transaction.seata.datasource}", func(name string, c Config) error {
			beanName := "seata." + name
			r.Provide(func(ctx *gs.ContextProvider, runtime *outbound.Runtime, client *seataclient.Client) (*gormcore.DB, error) {
				return newDB(ctx.Context, c, runtime, client)
			}).Name(beanName).Destroy((*gormcore.DB).Destroy)

			if c.Health {
				r.Provide(func(w *gormcore.DB) *health.Indicator {
					return gormcore.NewClientHealth("gorm:seata:", name, w)
				}, gs.TagArg(beanName)).Name("gorm:seata:" + name)
			}
			return nil
		})
	})
}

// newDB assembles the governed client for one entry: the seata-at-mysql
// driver under a gorm mysql dialector, the entry's pool, and the retry guard
// that keeps a statement inside a global transaction to one attempt. The
// The Client parameter is injected for ordering — the seata client's sql.Init
// registers the driver before the datasource opens — and is not called.
func newDB(ctx context.Context, c Config, runtime *outbound.Runtime, _ *seataclient.Client) (*gormcore.DB, error) {
	if c.Addr == "" {
		return nil, errutil.Explain(nil, "seata datasource: addr must be set")
	}
	log.Debug(ctx, log.TagAppDef, "creating seata at gorm client", func() []log.Field {
		return []log.Field{log.String("addr", c.Addr), log.String("db", c.DB)}
	})

	dsn := c.DSN()
	sqlDB, err := stdsql.Open(seatasql.SeataATMySQLDriver, dsn)
	if err != nil {
		return nil, errutil.Explain(err, "seata datasource: open driver")
	}
	spec := gormcore.Spec{
		Engine:    "mysql",
		Dialector: gormmysql.New(gormmysql.Config{Conn: sqlDB}),
		Pool:      c.Pool(),
		Service:   label.ServiceLabel("gorm:mysql", "", c.Addr),
		NoRetryWhen: func(ctx context.Context) bool {
			return tm.IsGlobalTx(ctx)
		},
	}
	db, err := gormcore.NewDB(ctx, spec, runtime, c.Ping)
	if err != nil {
		_ = sqlDB.Close()
		return nil, err
	}
	return db, nil
}
