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

package gormcore

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"go-spring.org/cloud/discovery"
	"go-spring.org/stdlib/testing/assert"
	"gorm.io/gorm"
	"gorm.io/gorm/callbacks"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/schema"
)

// The lifecycle tests below open a real gorm.DB through a hand-rolled fake
// dialector backed by a minimal database/sql driver (a Pinger-only Conn). That
// keeps this module dependency-free while exercising the full shared chain:
// gorm.Open → applyPoolSQL → wrapper (+ observe plugin) →
// governance (resilience callbacks) → Destroy.

// fakeConnector adapts the fake driver to database/sql.
type fakeConnector struct {
	failPing   bool
	pings      *atomic.Int32
	failPingAt int
}

func (c fakeConnector) Connect(context.Context) (driver.Conn, error) {
	return fakeConn{failPing: c.failPing, pings: c.pings, failPingAt: c.failPingAt}, nil
}
func (c fakeConnector) Driver() driver.Driver { return fakeDriver{} }

type fakeDriver struct{}

func (fakeDriver) Open(string) (driver.Conn, error) { return fakeConn{}, nil }

// fakeConn is a minimal Conn whose Ping answers from the failPing flag (or
// fails from the failPingAt-th ping on); no statement work is ever routed
// through it in these tests.
type fakeConn struct {
	failPing   bool
	pings      *atomic.Int32
	failPingAt int
}

func (c fakeConn) Prepare(string) (driver.Stmt, error) {
	return nil, errors.New("fake: prepare unsupported")
}
func (c fakeConn) Close() error              { return nil }
func (c fakeConn) Begin() (driver.Tx, error) { return nil, errors.New("fake: begin unsupported") }
func (c fakeConn) Ping(context.Context) error {
	if c.failPing {
		return errors.New("fake: ping refused")
	}
	if c.pings != nil && c.failPingAt > 0 && int(c.pings.Add(1)) >= c.failPingAt {
		return errors.New("fake: ping refused")
	}
	return nil
}

// fakeDialector hands gorm a *sql.DB over the fake driver and registers the
// default callbacks so Init's observe/resilience plugin registration finds its
// gorm:create/query/update/delete anchors.
type fakeDialector struct {
	failInit   bool
	failPing   bool
	failPingAt int
	closeSeen  *bool
}

func (d fakeDialector) Name() string { return "fake" }

func (d fakeDialector) Initialize(db *gorm.DB) error {
	if d.failInit {
		return errors.New("fake: initialize refused")
	}
	var pings atomic.Int32
	db.ConnPool = sql.OpenDB(fakeConnector{failPing: d.failPing, pings: &pings, failPingAt: d.failPingAt})
	callbacks.RegisterDefaultCallbacks(db, &callbacks.Config{})
	return nil
}

func (d fakeDialector) Migrator(*gorm.DB) gorm.Migrator { return nil }
func (d fakeDialector) DataTypeOf(*schema.Field) string { return "" }
func (d fakeDialector) DefaultValueOf(*schema.Field) clause.Expression {
	return clause.Expr{}
}
func (d fakeDialector) BindVarTo(w clause.Writer, _ *gorm.Statement, _ any) {
	_, _ = w.WriteString("?")
}
func (d fakeDialector) QuoteTo(clause.Writer, string)     {}
func (d fakeDialector) Explain(s string, _ ...any) string { return s }

func TestCommonPool(t *testing.T) {
	c := Common{
		PoolSettings: PoolSettings{
			MaxOpenConns:    10,
			MaxIdleConns:    5,
			ConnMaxLifetime: time.Hour,
			ConnMaxIdleTime: 30 * time.Minute,
			PingTimeout:     2 * time.Second,
			SlowThreshold:   100 * time.Millisecond,
		},
	}
	p := c.Pool()
	if p.MaxOpenConns != 10 || p.MaxIdleConns != 5 || p.ConnMaxLifetime != time.Hour ||
		p.ConnMaxIdleTime != 30*time.Minute || p.PingTimeout != 2*time.Second || p.SlowThreshold != 100*time.Millisecond {
		t.Fatalf("Pool() dropped fields: %+v", p)
	}
}

// TestNewPickPoolRequiresBackend pins the fail-loud rule the wiring relies on: a
// discovery-routed entry (service-name set) whose ${discovery} label named no
// bean must error instead of silently dialing the configured address.
func TestNewPickPoolRequiresBackend(t *testing.T) {
	c := Common{Addressing: discovery.Addressing{ServiceName: "user-db", Discovery: "nope"}}
	if _, _, err := c.NewPickPool(context.Background(), mustRuntime(t, mustLbManager(t), nil), "gorm:mysql:user-db"); err == nil {
		t.Fatal("expected an error when service-name is set but the label named no backend")
	}
	// No service-name → discovery not in effect, no backend needed.
	if ch, r, err := (Common{}).NewPickPool(context.Background(), nil, "gorm:mysql:127.0.0.1:3306"); err != nil || r != nil || ch != nil {
		t.Fatalf("expected (nil, nil, nil) without service-name, got %v, %v, %v", ch, r, err)
	}
}

func TestGormConfig(t *testing.T) {
	// No slow threshold → the logger is still installed (errors keep going
	// through go-spring.org/log); only slow-query logging is off, and gorm's
	// automatic ping is always disabled.
	cfg := GormConfig(PoolConfig{})
	if cfg.Logger == nil {
		t.Fatal("expected a logger even when SlowThreshold is unset")
	}
	if !cfg.DisableAutomaticPing {
		t.Fatal("expected gorm's automatic ping to be disabled")
	}
	// Slow threshold set → the same logger logs slow queries.
	if cfg := GormConfig(PoolConfig{SlowThreshold: 200 * time.Millisecond}); cfg.Logger == nil {
		t.Fatal("expected a logger when SlowThreshold is set")
	}
}

func TestOpenLifecycle(t *testing.T) {
	closed := false
	closerRan := false

	db, err := Open(Spec{
		Engine:    "fake",
		Service:   "gorm:fake:life",
		Dialector: fakeDialector{closeSeen: &closed},
		Pool:      PoolConfig{MaxOpenConns: 2, MaxIdleConns: 1, PingTimeout: time.Second},
		Closers:   []func(){func() { closerRan = true }},
	}, testCenter(t))
	assert.Error(t, err).Nil("open")
	defer func() { _ = db.Destroy() }()

	// Open installs both the observe plugin and the resilience callbacks, so the
	// DB is complete on return — nothing patches it here. The executor comes from
	// an unarmed manager (observe-only pass-through), and ApplyCallbacks still
	// wraps every processor, so this must succeed.

	if err := Ping(context.Background(), db.DB); err != nil {
		t.Fatalf("ping after init: %v", err)
	}
	if _, err := Stats(db.DB); err != nil {
		t.Fatalf("stats: %v", err)
	}

	if err := db.Destroy(); err != nil {
		t.Fatalf("destroy: %v", err)
	}
	if !closerRan {
		t.Fatal("destroy should run the registered closer")
	}
	// Ping after close proves the underlying pool was actually closed.
	if err := Ping(context.Background(), db.DB); err == nil {
		t.Fatal("expected ping to fail after Destroy closed the pool")
	}
}

func TestOpenDialectorFailure(t *testing.T) {
	_, err := Open(Spec{Engine: "fake", Dialector: fakeDialector{failInit: true}}, testCenter(t))
	if err == nil || !strings.Contains(err.Error(), "gorm open") {
		t.Fatalf("want gorm open error, got %v", err)
	}
}

func TestOpenDoesNotAutoPing(t *testing.T) {
	// gorm's automatic ping is disabled: Open assembles a DB even when the
	// backend refuses a ping. The ping switch is the only startup probe.
	db, err := Open(Spec{Engine: "fake", Dialector: fakeDialector{failPing: true}, Pool: PoolConfig{PingTimeout: 500 * time.Millisecond}}, testCenter(t))
	if err != nil {
		t.Fatalf("Open must not ping automatically, got %v", err)
	}
	defer func() { _ = db.Destroy() }()
	if err := Ping(context.Background(), db.DB); err == nil || !strings.Contains(err.Error(), "ping refused") {
		t.Fatalf("want the fake backend's ping to fail, got %v", err)
	}
}
