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

package StarterTDengine

import (
	"time"

	"go-spring.org/cloud/governance/dataplane/outbound/connpool"
	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
)

// Config defines the TDengine client configuration.
//
// The starter speaks the websocket wire protocol through the official
// driver-go/v3 taosWS driver — pure Go, no client library install, no CGO.
type Config struct {
	// Driver names the [Driver] bean that assembles this instance's client,
	// selected by bean name. An entry that does not set it inherits the family-level
	// `spring.tdengine.default-driver` (set once for every entry — the form an
	// organization's baseline uses for "all our instances share a driver"); an
	// empty value means the single Driver bean in the container — fine while
	// the bundled [DefaultDriver] is the only one, an error once the
	// application contributes its own. Naming a bean that does not exist fails
	// construction.
	Driver string `value:"${driver:=${spring.tdengine.default-driver:=}}"`

	// DSN is the TDengine websocket DSN in the driver's unified format:
	// [user[:password]@]ws(host:port)/[dbname][?params],
	// e.g., "root:taosdata@ws(127.0.0.1:6041)/power".
	DSN string `value:"${dsn}" expr:"$ != ''"`

	// Pool is the shared connection-pool block (see [connpool.Settings]), the
	// one every pooled starter binds the same way. This driver runs a native
	// database/sql pool, so the block is translated onto it: MaxActive is
	// SetMaxOpenConns, MaxIdle is SetMaxIdleConns, MaxLifetime is
	// SetConnMaxLifetime (a connection's total age — the same meaning
	// database/sql gives it). Pool metrics are always registered when the
	// runtime carries a pool observer.
	Pool connpool.Settings `value:"${pool}"`

	// Ping enables the startup connectivity probe: when true the constructor
	// pings the backend once and fails startup if it is unreachable, surfacing
	// misconfiguration early. Default is false: a backend that is not up yet
	// must not block the application from starting; connectivity problems
	// surface on first use instead. Set true to restore fail-fast behaviour.
	Ping bool `value:"${ping:=false}"`

	// PingTimeout bounds the startup probe run by Ping. The 1500ms default
	// covers what ONE probe pays - dial, TLS handshake, auth and a trivial
	// request - so raise it only for a genuinely slow handshake; a server that
	// is not up yet is a reason to leave Ping off, not a longer wait.
	PingTimeout time.Duration `value:"${ping-timeout:=1500ms}" expr:"int($) > 0"`

	// Health controls whether the starter contributes a health.Indicator bean
	// for this instance (readiness/startup probes via starter-actuator). On by
	// default; set false to keep this instance out of the aggregated health
	// report, e.g. for a backend whose downtime must not pull the pod out of
	// rotation.
	Health bool `value:"${health:=true}"`

	// The embedded [resilience.TimeoutRetry] is this instance's STATIC
	// timeout/retry baseline, seeded into the governance channel at
	// construction: the policy a call runs under when the pushed document
	// names no rule for this label — a pushed rule always wins, so this is
	// the "set a sensible default in config, adjust urgently through
	// governance" split. A leg left unset adopts the family's conservative
	// floor for it, field-wise (see [resilience.Conservative]) — no budget
	// leg ever stays open. Keys: timeout, connect-timeout, retry.* — the
	// same shape [discovery.Addressing] uses for its shared block.
	resilience.TimeoutRetry
}
