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

// Package gormcore is the shared scaffolding behind every go-spring gorm
// dialect starter (mysql, postgres, clickhouse, sqlserver, sqlite). Each
// dialect starter owns its Config + DSN + TLS/discovery dialing and its
// per-instance Driver seam, and hands the driver-agnostic remainder —
// connection-pool tuning, the open/ping sequence, the DB wrapper + its
// observe/resilience lifecycle and the health indicator — to this package, so
// the five starters share one implementation instead of copy-pasting it each.
package gormcore

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"go-spring.org/cloud/discovery"
	"go-spring.org/cloud/governance/dataplane/outbound"
	"go-spring.org/cloud/governance/dataplane/outbound/loadbalance"
	"go-spring.org/log"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// PoolConfig carries the driver-agnostic connection-pool and logging settings
// shared by every gorm dialect starter. Each driver Config holds these same
// fields (via [Common]) and copies them into a PoolConfig before calling [Open].
type PoolConfig struct {
	MaxOpenConns    int           // Max open connections (0 = unlimited)
	MaxIdleConns    int           // Max idle connections (0 = default 2)
	ConnMaxLifetime time.Duration // Max lifetime of a connection (0 = unlimited)
	ConnMaxIdleTime time.Duration // Max idle time of a connection (0 = unlimited)
	PingTimeout     time.Duration // Extra startup probe bound (0 = 1500ms)
	SlowThreshold   time.Duration // GORM slow-query log threshold (0 = no slow-query logs)
}

// PoolSettings is the transport-agnostic half of the shared config block:
// connection-pool tuning, the startup ping bound and the slow-query log
// threshold. Every dialect starter binds these keys, including in-process
// engines like sqlite that have no network transport at all.
type PoolSettings struct {
	// Connection pool tuning. A zero value leaves the database/sql default in
	// place (see sql.DB.SetMaxOpenConns and friends).
	MaxOpenConns    int           `value:"${max-open-conns:=0}"`     // Max open connections (0 = unlimited)
	MaxIdleConns    int           `value:"${max-idle-conns:=0}"`     // Max idle connections (0 = default 2)
	ConnMaxLifetime time.Duration `value:"${conn-max-lifetime:=0}"`  // Max lifetime of a connection (0 = unlimited)
	ConnMaxIdleTime time.Duration `value:"${conn-max-idle-time:=0}"` // Max idle time of a connection (0 = unlimited)

	// PingTimeout bounds the startup connectivity probe run when [Ping] is
	// enabled, so a backend that cannot be reached fails construction within this
	// window.
	PingTimeout time.Duration `value:"${ping-timeout:=1500ms}"`

	// SlowThreshold sets the GORM slow-query logging threshold: queries slower
	// than this are logged at warn level through go-spring.org/log. 0 disables
	// slow-query logging; SQL errors are still reported through go-spring.org/log.
	SlowThreshold time.Duration `value:"${slow-threshold:=0}"`

	// Ping enables the startup connectivity probe: when true, the constructor
	// pings the backend once within PingTimeout and fails startup if it is
	// unreachable. Default is false: construction does not connect to the
	// backend (gorm's automatic ping is disabled and the mysql/clickhouse
	// version probes are skipped), so a backend that is not up yet must not
	// block the application from starting; connectivity problems surface on
	// first use instead.
	Ping bool `value:"${ping:=false}"`

	// Health controls whether the starter contributes a health.Indicator bean
	// for this instance (readiness/startup probes via starter-actuator). On by
	// default; set false to keep this instance out of the aggregated health
	// report, e.g. for a backend whose downtime must not pull the pod out of
	// rotation.
	Health bool `value:"${health:=true}"`
}

// Common is the config block every network gorm dialect starter shares:
// PoolSettings plus service-discovery routing and the observe kill switch.
// A dialect's Config embeds it (anonymously, so conf binds these fields at the
// same level) alongside its own connection-specific fields. Starters with no
// network transport (e.g. sqlite) embed only [PoolSettings] instead.
type Common struct {
	PoolSettings

	// Addressing is the shared discovery-citation block: ServiceName switches
	// the entry to discovery routing (the connection then dials a live instance
	// resolved from the backend instead of the configured address), Discovery
	// cites the backend bean by name on the entry itself — there is no
	// family-wide fallback. See discovery.Addressing for the shared contract.
	discovery.Addressing

	// Scheme narrows discovery to endpoints of one transport scheme (e.g. "tls",
	// "https"). Empty (the default) returns every scheme; set it when a service
	// exposes both plain and secure instances and this client should reach only
	// one. Only consulted when ServiceName is set.
	Scheme string `value:"${scheme:=}"`

	// RetryWrites lifts the no-retry guard on write statements (create, update,
	// delete, raw). Off by default: a governance retry re-runs the statement,
	// so a write whose reply was lost could execute twice. Turn it on only for
	// writes made idempotent by the caller, and own that guarantee.
	RetryWrites bool `value:"${retry-writes:=false}"`
}

// Pool extracts the connection-pool and logging settings into a PoolConfig.
func (c PoolSettings) Pool() PoolConfig {
	return PoolConfig{
		MaxOpenConns:    c.MaxOpenConns,
		MaxIdleConns:    c.MaxIdleConns,
		ConnMaxLifetime: c.ConnMaxLifetime,
		ConnMaxIdleTime: c.ConnMaxIdleTime,
		PingTimeout:     c.PingTimeout,
		SlowThreshold:   c.SlowThreshold,
	}
}

// NewPickPool builds the entry's discovery arm: the by-name resolver over the
// backend its ${discovery} label cites, and the governed [loadbalance.Chain] the
// dialect's DialContext reads on every new connection. The dialect calls it only
// when in-process discovery applies
// ([go-spring.org/cloud/governance/dataplane/outbound.Runtime.UsesDiscovery]); mesh mode
// never reaches here, because the sidecar owns discovery+LB and the client dials
// its configured address. An entry with no service-name is not
// discovery-configured: this returns (nil, nil, nil) and the caller dials its
// configured address. A discovery-routed entry whose label names no backend
// fails loud instead (see [outbound.Runtime.DiscoveryResolver]).
//
// service is the entry's governance label ([label.ServiceLabel], e.g.
// "gorm:mysql:orders-db"). The chain is registered under that label as it is
// built, so one client.loadbalance.services[N] rule that matches the entry's
// protection executor also governs its balancing strategy and outlier
// suspension — and a rule that moves that selection REBUILDS the chain rather
// than retuning it. The registration is one-way — released with the
// loadbalance authority, not on client teardown (see [loadbalance.Manager.Close]).
func (c Common) NewPickPool(ctx context.Context, runtime *outbound.Runtime, service string) (*loadbalance.Chain, discovery.Resolver, error) {
	if c.ServiceName == "" {
		return nil, nil, nil
	}
	resolver, err := runtime.DiscoveryResolver(ctx, "gorm", c.Discovery, c.ServiceName, c.Scheme)
	if err != nil {
		return nil, nil, err
	}
	chain, err := runtime.LoadBalance.Chain(resolver, service)
	return chain, resolver, err
}

// logWriter adapts GORM's logger onto the repo log core: every message GORM
// writes (slow queries at warn level, errors) is emitted through log.Warn
// with the default application tag, so slow-query output lands in the
// configured appenders instead of raw stdout.
type logWriter struct{}

// Printf implements gorm logger.Writer. GORM calls it once per message with a
// trailing newline; the newline is stripped before re-logging.
func (logWriter) Printf(format string, args ...any) {
	if msg := strings.TrimRight(fmt.Sprintf(format, args...), "\r\n"); msg != "" {
		log.Warn(log.RootFields(), log.TagAppDef, "done", log.String("msg", msg))
	}
}

// GormConfig builds the *gorm.Config for a client. gorm's own automatic ping is
// disabled: the startup connectivity check is the entry's ping switch (run by
// the dialect wiring through [StartupPing]), bounded by PingTimeout. GORM's
// logger always writes through go-spring.org/log (TagAppDef), not the Go
// standard library; SlowThreshold 0 disables slow-query logging, and SQL errors
// are still reported through the same writer.
func GormConfig(pool PoolConfig) *gorm.Config {
	return &gorm.Config{
		DisableAutomaticPing: true,
		Logger: logger.New(
			logWriter{},
			logger.Config{
				SlowThreshold: pool.SlowThreshold,
				LogLevel:      logger.Warn,
				Colorful:      false,
			},
		),
	}
}

// applyPoolSQL applies the same settings to a raw pool. The router calls it for
// every per-endpoint pool it opens, so each endpoint honors the instance's
// budget rather than database/sql defaults. A zero field leaves the
// database/sql default in place.
func applyPoolSQL(sqlDB *sql.DB, pool PoolConfig) {
	if pool.MaxOpenConns > 0 {
		sqlDB.SetMaxOpenConns(pool.MaxOpenConns)
	}
	if pool.MaxIdleConns > 0 {
		sqlDB.SetMaxIdleConns(pool.MaxIdleConns)
	}
	if pool.ConnMaxLifetime > 0 {
		sqlDB.SetConnMaxLifetime(pool.ConnMaxLifetime)
	}
	if pool.ConnMaxIdleTime > 0 {
		sqlDB.SetConnMaxIdleTime(pool.ConnMaxIdleTime)
	}
}

// Ping verifies the connection pool behind db can reach the database. It is a
// readiness/health-check hook usable by callers or an external checker.
func Ping(ctx context.Context, db *gorm.DB) error {
	sqlDB, err := db.DB()
	if err != nil {
		return err
	}
	return sqlDB.PingContext(ctx)
}

// Stats exposes the runtime connection-pool statistics (InUse, Idle,
// WaitCount, ...) behind db without requiring OpenTelemetry.
func Stats(db *gorm.DB) (sql.DBStats, error) {
	sqlDB, err := db.DB()
	if err != nil {
		return sql.DBStats{}, err
	}
	return sqlDB.Stats(), nil
}

// Stats reports the connection-pool counters of the wrapped DB. For a
// discovery-routed instance it is the SUM over the per-endpoint pools (the
// seed included); MaxOpenConnections is 0 when any pool is unlimited.
func (o *DB) Stats() sql.DBStats {
	if o.router != nil {
		return o.router.Stats()
	}
	sqlDB, err := o.DB.DB()
	if err != nil {
		return sql.DBStats{}
	}
	return sqlDB.Stats()
}
