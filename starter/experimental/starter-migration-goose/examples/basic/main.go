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

package main

import (
	"context"
	"fmt"
	"os"

	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/database"
	"go-spring.org/cloud/smoke"
	"go-spring.org/spring/gs"
	gormcore "go-spring.org/starter-gorm"
	_ "go-spring.org/starter-gorm-sqlite" // turns spring.gorm.app into a *gormcore.DB named "app"
	_ "go-spring.org/starter-migration-goose"
)

// App holds the migrated database so the smoke test can inspect it. Exporting
// it as gs.Rooter makes it a root bean, so the container wires it and shares
// the same *gormcore.DB the starter's Runner migrated — the one the gorm
// family provides for the spring.gorm.app entry.
type App struct {
	DB *gormcore.DB `autowire:"app"`
}

func newApp() *App { return &App{} }

func main() {
	gs.Provide(newApp).As[gs.Rooter]()

	smoke.Run(runTest)
}

// runTest asserts the guarantees against the already-migrated database and
// exits non-zero on any deviation so check.sh fails.
func runTest(ctx context.Context, ts *struct {
	App *App `autowire:""`
}) {
	app := ts.App

	// Guarantee 1 — startup apply: the starter's Runner ran both migrations
	// at startup, so goose_db_version records two versions and
	// widgets is seeded with two rows.
	var applied, widgets int64
	app.DB.Table("goose_db_version").Count(&applied)
	app.DB.Table("widgets").Count(&widgets)
	if applied < 2 || widgets != 2 {
		smoke.Fail("startup apply: goose_db_version=%d widgets=%d, want 2/2", applied, widgets)
	}
	fmt.Println("startup apply OK: 2 migrations applied, widgets seeded with 2 rows")

	// Guarantee 2 — idempotency: a second goose provider over the same database
	// and the same directory applies nothing.
	sqlDB, err := app.DB.DB.DB()
	if err != nil {
		smoke.Fail("idempotency: DB(): %v", err)
	}
	provider, err := goose.NewProvider("", sqlDB, os.DirFS("./sql"),
		goose.WithStore(mustStore(goose.DialectSQLite3)))
	if err != nil {
		smoke.Fail("idempotency: provider: %v", err)
	}
	res, err := provider.Up(ctx)
	if err != nil || len(res) != 0 {
		smoke.Fail("idempotency: applied: %v, res=%d", err, len(res))
	}
	fmt.Println("idempotency OK: second run applied 0 migrations")
}

func mustStore(d goose.Dialect) database.Store {
	store, err := database.NewStore(database.Dialect(d), "goose_db_version")
	if err != nil {
		panic(err)
	}
	return store
}
