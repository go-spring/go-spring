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
	"os"
	"path/filepath"
	"testing"

	"go-spring.org/spring/gs"
	gormcore "go-spring.org/starter-gorm"
	_ "go-spring.org/starter-gorm-sqlite" // the gorm family, providing *gormcore.DB
	"go-spring.org/stdlib/testing/assert"
)

// TestRunnerMigratesGormFamilyDatabase runs the Runner through the container
// against what a gorm dialect starter really provides, with db-ref left empty
// so the only database is picked. The Runner used to collect bare *gorm.DB
// beans, which no starter provides, so it never found a database in an
// application that used the framework's own gorm family.
func TestRunnerMigratesGormFamilyDatabase(t *testing.T) {
	dir := t.TempDir()
	sql := "-- +goose Up\n" +
		"CREATE TABLE widgets (id INTEGER PRIMARY KEY, name TEXT);\n" +
		"INSERT INTO widgets (id, name) VALUES (1, 'wrench');\n" +
		"-- +goose Down\n" +
		"DROP TABLE widgets;\n"
	if err := os.WriteFile(filepath.Join(dir, "00001_init.sql"), []byte(sql), 0o600); err != nil {
		t.Fatal(err)
	}

	gs.Configure(func(app gs.App) {
		app.Property("spring.gorm.app.backend", "sqlite")
		// Each connection opens its own in-memory store, so one connection
		// keeps the migrated schema visible to the test.
		app.Property("spring.gorm.app.file", ":memory:")
		app.Property("spring.gorm.app.max-open-conns", "1")
		app.Property("spring.migration.app.dir", dir)
	}).RunTest(t, func(ts *struct {
		DB *gormcore.DB `autowire:"app"`
	}) {
		// Runners run before the test function, so the schema is in place.
		// goose also records its own baseline as version 0, so count above it.
		var applied, widgets int64
		assert.Error(t, ts.DB.Table("goose_db_version").Where("version_id > ?", 0).
			Count(&applied).Error).Nil()
		assert.Error(t, ts.DB.Table("widgets").Count(&widgets).Error).Nil()
		assert.That(t, applied).Equal(int64(1))
		assert.That(t, widgets).Equal(int64(1))
	})
}
