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

package StarterGormSQLite

import (
	"context"
	"testing"

	"go-spring.org/cloud/actuator/health"
	"go-spring.org/spring/gs"
	gormcore "go-spring.org/starter-gorm"
	"go-spring.org/stdlib/testing/assert"
)

// The glebarez driver is pure Go, so these tests run the real assembly chain —
// gs container → BindByBackend → build → gormcore.Open → Init (observe + resilience
// callbacks) → real SQL — against an in-memory SQLite database, no docker and
// no cgo required.

// kv is the toy model the lifecycle test round-trips through the DB.
type kv struct {
	Key   string `gorm:"primaryKey"`
	Value string
}

// TestSqliteAssembly covers the full happy path: one configured instance opens
// a real in-memory database, the bound defaults hold, real SQL round-trips, the
// per-instance health indicator reports UP, and the wrapper queries work after
// Init installed the observe plugin + resilience callbacks.
func TestSqliteAssembly(t *testing.T) {
	gs.Web(false).Configure(func(app gs.App) {
		app.Property("spring.gorm.mem.backend", "sqlite")
		app.Property("spring.gorm.mem.file", ":memory:")
	}).RunTest(t, func(s *struct {
		DBs  []*gormcore.DB      `autowire:""`
		Inds []*health.Indicator `autowire:""`
	}) {
		if len(s.DBs) != 1 {
			t.Fatalf("want 1 DB bean, got %d", len(s.DBs))
		}
		db := s.DBs[0]
		if err := gormcore.Ping(context.Background(), db.DB); err != nil {
			t.Fatalf("opened instance must ping: %v", err)
		}

		// Real SQL through the shared wrapper: migrate, insert, query back.
		if err := db.AutoMigrate(&kv{}); err != nil {
			t.Fatalf("automigrate: %v", err)
		}
		if err := db.Create(&kv{Key: "hello", Value: "world"}).Error; err != nil {
			t.Fatalf("create: %v", err)
		}
		var got kv
		if err := db.First(&got, "key = ?", "hello").Error; err != nil {
			t.Fatalf("query: %v", err)
		}
		if got.Value != "world" {
			t.Fatalf("round-trip mismatch: got %+v", got)
		}

		// One health indicator per instance, named after the instance.
		if len(s.Inds) != 1 || s.Inds[0].Name != "gorm:sqlite:mem" {
			t.Fatalf("want gorm:sqlite:mem indicator, got %+v", s.Inds)
		}
		if err := s.Inds[0].Probe(context.Background()); err != nil {
			t.Fatalf("indicator must report UP: %v", err)
		}
	})
}

// TestSqliteMultiInstance pins the registration contract this starter now owns
// itself: exactly one *DB plus one health.Indicator per configured entry, and
// every DB bean named after its entry alone so an application selects an
// instance by name. It is the multi-instance half of [TestSqliteAssembly].
func TestSqliteMultiInstance(t *testing.T) {
	gs.Web(false).Configure(func(app gs.App) {
		app.Property("spring.gorm.mem.backend", "sqlite")
		app.Property("spring.gorm.mem.file", ":memory:")
		app.Property("spring.gorm.audit.backend", "sqlite")
		app.Property("spring.gorm.audit.file", ":memory:")
	}).RunTest(t, func(s *struct {
		Mem   *gormcore.DB        `autowire:"mem"`
		Audit *gormcore.DB        `autowire:"audit"`
		DBs   []*gormcore.DB      `autowire:""`
		Inds  []*health.Indicator `autowire:""`
	}) {
		if s.Mem == nil || s.Audit == nil {
			t.Fatalf("both entry-named beans must resolve by name, got %v, %v", s.Mem, s.Audit)
		}
		if s.Mem == s.Audit {
			t.Fatal("each entry must get its own DB bean")
		}
		if len(s.DBs) != 2 {
			t.Fatalf("want 2 DB beans, got %d", len(s.DBs))
		}
		if len(s.Inds) != 2 {
			t.Fatalf("want 2 indicators, got %d", len(s.Inds))
		}
		names := map[string]bool{}
		for _, ind := range s.Inds {
			names[ind.Name] = true
			if err := ind.Probe(context.Background()); err != nil {
				t.Fatalf("indicator %s must report UP: %v", ind.Name, err)
			}
		}
		if !names["gorm:sqlite:mem"] || !names["gorm:sqlite:audit"] {
			t.Fatalf("want one indicator per entry, got %v", names)
		}
	})
}

// TestSqliteIgnoresOtherBackends pins the discriminator: an entry whose backend
// names another dialect belongs to that dialect's starter and is never bound
// against sqlite's schema, so it registers nothing here and does not fail.
func TestSqliteIgnoresOtherBackends(t *testing.T) {
	gs.Web(false).Configure(func(app gs.App) {
		app.Property("spring.gorm.mem.backend", "mysql")
		app.Property("spring.gorm.mem.addr", "127.0.0.1:3306")
	}).RunTest(t, func(s *struct {
		DBs  []*gormcore.DB      `autowire:""`
		Inds []*health.Indicator `autowire:""`
	}) {
		if len(s.DBs) != 0 || len(s.Inds) != 0 {
			t.Fatalf("sqlite must ignore entries claiming another backend, got %d DB / %d indicators", len(s.DBs), len(s.Inds))
		}
	})
}

// TestSqliteNotTriggered proves the conditional wiring: with no spring.gorm
// entries the starter registers nothing and the app starts.
func TestSqliteNotTriggered(t *testing.T) {
	gs.Web(false).RunTest(t, func(s *struct {
		DBs  []*gormcore.DB      `autowire:""`
		Inds []*health.Indicator `autowire:""`
	}) {
		if len(s.DBs) != 0 || len(s.Inds) != 0 {
			t.Fatalf("starter must stay dormant without config, got %d DB / %d indicators", len(s.DBs), len(s.Inds))
		}
	})
}

// TestBuildSpec pins the Spec the dialect hands to gormcore for this Config:
// the engine service label and its dialector.
func TestBuildSpec(t *testing.T) {
	c := Config{File: ":memory:"}
	spec, err := build(context.Background(), c, nil)
	assert.Error(t, err).Nil("build")
	if spec.Dialector == nil {
		t.Fatal("build must return a dialector")
	}
	if spec.Dialector.Name() != "sqlite" {
		t.Fatalf("dialector name: want sqlite, got %s", spec.Dialector.Name())
	}
}
