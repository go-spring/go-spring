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

package StarterMigrationGoose

import (
	"context"
	"os"
	"sort"

	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/database"
	"go-spring.org/log"
	gormcore "go-spring.org/starter-gorm"
	"go-spring.org/stdlib/errutil"
)

// Runner applies the configured goose migrations at startup. It is a
// [gs.Runner]: the container invokes Run after every bean is wired but before
// any server starts, so a DAO never queries a table a migration has not yet
// created. Its exported fields are populated by the IoC container.
type Runner struct {
	// Entries binds ${spring.migration} — one map entry per database.
	Entries map[string]Config `value:"${spring.migration}"`

	// DBs collects every *gormcore.DB bean — what a gorm dialect starter
	// provides — keyed by bean name, so an entry's
	// db-ref selects one. Optional so the missing case is a clear message, not
	// a wiring failure.
	DBs map[string]*gormcore.DB `autowire:"?"`
}

// Run applies each enabled entry's migrations in a stable (name-sorted) order.
// Any failure aborts startup — a database left in an unknown schema state must
// not serve traffic.
func (r *Runner) Run(ctx context.Context) error {
	names := make([]string, 0, len(r.Entries))
	for name := range r.Entries {
		names = append(names, name)
	}
	sort.Strings(names)

	for _, name := range names {
		cfg := r.Entries[name]
		if !cfg.Enabled {
			log.Info(ctx, log.TagAppDef, "skip disabled migration", log.String("name", name))
			continue
		}
		db, err := r.resolveDB(name, cfg)
		if err != nil {
			return err
		}
		if err := migrateOne(ctx, db, cfg); err != nil {
			return errutil.Explain(err, "migration %q", name)
		}
	}
	return nil
}

// resolveDB picks the *gormcore.DB bean for an entry: db-ref when named, the only
// bean when exactly one exists, an error otherwise.
func (r *Runner) resolveDB(name string, cfg Config) (*gormcore.DB, error) {
	if cfg.DBRef != "" {
		db, ok := r.DBs[cfg.DBRef]
		if !ok {
			return nil, errutil.Explain(nil, "no *gormcore.DB bean named %q (known: %v)", cfg.DBRef, keys(r.DBs))
		}
		return db, nil
	}
	switch len(r.DBs) {
	case 1:
		for _, db := range r.DBs {
			return db, nil
		}
	case 0:
		return nil, errutil.Explain(nil, "entry %q: no *gormcore.DB bean found; open a database starter first", name)
	default:
		return nil, errutil.Explain(nil, "entry %q: several *gormcore.DB beans exist (known: %v); set db-ref", name, keys(r.DBs))
	}
	return nil, nil
}

// migrateOne bridges the gorm connection to goose and applies every pending
// migration in cfg.Dir, forward-only.
func migrateOne(ctx context.Context, db *gormcore.DB, cfg Config) error {
	if cfg.Dir == "" {
		return errutil.Explain(nil, "dir is required (directory of V<version>__<name>.sql files)")
	}
	if _, err := os.Stat(cfg.Dir); err != nil {
		return errutil.Explain(err, "migration dir %q", cfg.Dir)
	}
	// db.DB is the embedded *gorm.DB; its DB() is the handle goose runs on.
	sqlDB, err := db.DB.DB()
	if err != nil {
		return errutil.Explain(err, "gorm connection has no *sql.DB")
	}
	dialect, err := gooseDialect(db.Dialector.Name())
	if err != nil {
		return err
	}

	store, err := database.NewStore(database.Dialect(dialect), cfg.Table)
	if err != nil {
		return errutil.Explain(err, "goose store")
	}
	// With a custom store goose derives the dialect from the store itself, so
	// the provider-level dialect must be empty.
	provider, err := goose.NewProvider("", sqlDB, os.DirFS(cfg.Dir),
		goose.WithStore(store),
		goose.WithAllowOutofOrder(cfg.AllowMissing),
	)
	if err != nil {
		return errutil.Explain(err, "goose provider")
	}
	res, err := provider.Up(ctx)
	if err != nil {
		return err
	}
	if len(res) == 0 {
		log.Info(ctx, log.TagAppDef, "goose: no pending migrations")
		return nil
	}
	for _, m := range res {
		log.Info(ctx, log.TagAppDef, "goose: applied migration", log.String("path", m.Source.Path))
	}
	return nil
}

// gooseDialect maps a gorm dialector name onto goose's dialect enum.
func gooseDialect(name string) (goose.Dialect, error) {
	switch name {
	case "mysql":
		return goose.DialectMySQL, nil
	case "postgres":
		return goose.DialectPostgres, nil
	case "sqlite":
		return goose.DialectSQLite3, nil
	case "sqlserver":
		return goose.DialectMSSQL, nil
	case "clickhouse":
		return goose.DialectClickHouse, nil
	default:
		return "", errutil.Explain(nil, "goose has no dialect for gorm dialector %q", name)
	}
}

func keys(m map[string]*gormcore.DB) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
