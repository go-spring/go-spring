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
// dialect starter (mysql, postgres, clickhouse, sqlserver). Each driver starter
// owns its dialect-specific Config + DSN + TLS/discovery dialing and hands the
// driver-agnostic remainder — connection-pool tuning, the open/ping/customize
// sequence, the DB wrapper + its observe/resilience lifecycle, the health
// indicator, and the post-open extension seam — to this package, so the four
// starters share one implementation instead of copy-pasting it each.
package gormcore

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"go-spring.org/cloud/discovery"
	"go-spring.org/cloud/governance/dataplane/outbound/loadbalance"
	"go-spring.org/log"
	"go-spring.org/stdlib/errutil"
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
	PingTimeout     time.Duration // Startup connectivity-check bound (0 = 1500ms)
	SlowThreshold   time.Duration // GORM slow-query log threshold (0 = off)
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

	// PingTimeout bounds the startup connectivity check (run only when [Ping] is
	// enabled). The client then fails fast during creation if the server cannot
	// be reached within this window.
	PingTimeout time.Duration `value:"${ping-timeout:=1500ms}"`

	// SlowThreshold enables GORM slow-query logging when > 0: queries slower than
	// this are logged at warn level.
	SlowThreshold time.Duration `value:"${slow-threshold:=0}"`

	// Ping enables the startup connectivity probe: when true the constructor
	// pings the backend once and fails startup if it is unreachable, surfacing
	// misconfiguration early. Default is false: a backend that is not up yet
	// must not block the application from starting; connectivity problems
	// surface on first use instead. Set true to restore fail-fast behaviour.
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

// NewResolver resolves the discovery backend the entry's ${discovery} label
// cites into a by-name resolver that re-reads the service's live endpoint
// snapshot. backend is that already-resolved bean, passed down by the dialect's
// Build. The dialect calls this only when in-process discovery applies
// ([go-spring.org/cloud/governance/dataplane/outbound.Runtime.UsesDiscovery]); mesh mode never reaches here, because the
// sidecar owns discovery+LB and the client dials its configured address.
//
// An entry with no service-name is simply not discovery-configured, so this
// returns (nil, nil) — the helper stays total for hand-built callers. A
// discovery-routed entry whose label named no backend fails loud instead of
// silently dialing the configured address. Freshness lives inside the backend,
// so there is nothing to release.
func (c Common) NewResolver(ctx context.Context, backend discovery.Discovery) (discovery.Resolver, error) {
	if c.ServiceName == "" {
		return nil, nil
	}
	if backend == nil {
		if c.Discovery == "" {
			return nil, errutil.Explain(nil, "gorm: instance routes by service-name but sets no discovery backend (set <prefix>.<name>.discovery to the name of a discovery backend bean)")
		}
		return nil, errutil.Explain(nil, "gorm: instance cites discovery backend %q but no such bean exists (register a discovery backend bean under that name)", c.Discovery)
	}
	return discovery.NewResolver(ctx, backend, c.ServiceName, c.Scheme)
}

// NewPickPool builds the shared per-connection endpoint selector over the
// resolver from [Common.NewResolver]: a [loadbalance.Chain] the dialect
// starter's DialContext reads on every new connection. The dialect calls it only
// when in-process discovery applies; an entry with no service-name returns
// (nil, nil, nil) — there is no chain to build and the caller dials its
// configured address. Otherwise the chain (and its source resolver, which has no
// resources to release) is built and registered.
//
// service is the entry's governance label ([label.ServiceLabel], e.g.
// "gorm:mysql:orders-db"). The chain is built with a suspension tracker and
// registered under that label as it is built, so one
// client.loadbalance.services[N] rule that matches the entry's protection
// executor also governs its balancing strategy and outlier suspension — and a
// rule that moves that selection REBUILDS the chain (balancer, tracker and pool)
// rather than retuning it. The registration is one-way — released with the
// loadbalance authority, not on client teardown (see loadbalance.Manager.Close).
//
// lbMgr is the injected endpoint-selection authority, threaded down from the
// dialect (which receives it from the gs module ctor); it must be non-nil.
func (c Common) NewPickPool(ctx context.Context, backend discovery.Discovery, service string, lbMgr *loadbalance.Manager) (*loadbalance.Chain, discovery.Resolver, error) {
	resolver, err := c.NewResolver(ctx, backend)
	if err != nil || resolver == nil {
		return nil, resolver, err
	}
	chain, err := lbMgr.Chain(ctx, resolver, service)
	return chain, resolver, err
}

// logWriter adapts GORM's logger onto the repo log core: every message GORM
// writes (slow queries at warn level, errors) is emitted through log.Warnf
// with the default application tag, so slow-query output lands in the
// configured appenders instead of raw stdout.
type logWriter struct{}

// Printf implements gorm logger.Writer. GORM calls it once per message with a
// trailing newline; the newline is stripped before re-logging.
func (logWriter) Printf(format string, args ...any) {
	if msg := strings.TrimRight(fmt.Sprintf(format, args...), "\r\n"); msg != "" {
		log.Warn(context.Background(), log.TagAppDef, "done", log.String("msg", msg))
	}
}

// GormConfig builds the *gorm.Config for a client. When SlowThreshold is set,
// GORM's logger reports queries slower than the threshold at warn level
// through go-spring.org/log (TagAppDef), not the Go standard library.
func GormConfig(pool PoolConfig) *gorm.Config {
	cfg := &gorm.Config{}
	if pool.SlowThreshold > 0 {
		cfg.Logger = logger.New(
			logWriter{},
			logger.Config{
				SlowThreshold: pool.SlowThreshold,
				LogLevel:      logger.Warn,
				Colorful:      false,
			},
		)
	}
	return cfg
}

// ApplyPool applies the configured connection-pool settings to db. It does not
// probe: the startup connectivity check is a separate step ([Ping]), run by the
// wiring after [Open] returns, so the client is assembled complete (observe +
// governance) before it is probed. (gorm.Open itself already pings on initialize unless
// DisableAutomaticPing is set, so a dead backend still fails fast at open.)
func ApplyPool(db *gorm.DB, pool PoolConfig) error {
	sqlDB, err := db.DB()
	if err != nil {
		return err
	}
	return applyPoolSQL(sqlDB, pool)
}

// applyPoolSQL applies the same settings to a raw pool. The router calls it for
// every per-endpoint pool it opens, so each endpoint honors the instance's
// budget rather than database/sql defaults. A zero field leaves the
// database/sql default in place (see [ApplyPool]).
func applyPoolSQL(sqlDB *sql.DB, pool PoolConfig) error {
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
	return nil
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
