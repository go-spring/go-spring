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

// config.go is the config concept: the per-instance Config bound under
// ${spring.mongodb}.*.

package StarterMongoDB

import (
	"time"

	"go-spring.org/cloud/discovery"
	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
	"go-spring.org/cloud/security"
)

// Config defines MongoDB client connection configuration.
type Config struct {
	// URI is the MongoDB connection string,
	// e.g., "mongodb://127.0.0.1:27017".
	URI string `value:"${uri}" expr:"$ != ''"`

	// Username is the username for authentication. When empty, credentials are
	// taken solely from the URI (if any). Default is empty.
	Username string `value:"${username:=}"`

	// Password is the password for authentication, default is empty.
	Password string `value:"${password:=}"`

	// AuthSource is the database against which credentials are verified,
	// e.g., "admin". Default is empty (driver default).
	AuthSource string `value:"${auth-source:=}"`

	// AuthMechanism is the authentication mechanism, e.g., "SCRAM-SHA-256".
	// Default is empty (driver negotiates automatically).
	AuthMechanism string `value:"${auth-mechanism:=}"`

	// DialTimeout is the timeout for establishing the initial connection (the
	// driver's connect timeout and the dialer's timeout), 0 uses the driver
	// default, e.g., "10s". Distinct from the embedded TimeoutRetry's
	// connect-timeout, which is the per-round governance connect budget.
	DialTimeout time.Duration `value:"${dial-timeout:=10s}" expr:"int($) >= 0"`

	// ServerSelectionTimeout bounds how long the driver waits to find a suitable
	// server before failing, 0 uses the driver default, e.g., "30s".
	ServerSelectionTimeout time.Duration `value:"${server-selection-timeout:=0}" expr:"int($) >= 0"`

	// MaxPoolSize is the maximum number of connections in the pool,
	// 0 uses the driver default, e.g., "100".
	MaxPoolSize uint64 `value:"${max-pool-size:=100}"`

	// MinPoolSize is the minimum number of connections in the pool, default is 0.
	MinPoolSize uint64 `value:"${min-pool-size:=0}"`

	// MaxConnIdleTime is the maximum time a connection may remain idle in the
	// pool before being closed, 0 means no limit, e.g., "5m".
	MaxConnIdleTime time.Duration `value:"${max-conn-idle-time:=0}" expr:"int($) >= 0"`

	// TLS configures transport encryption for the connection. It is the shared
	// block from spring/cloud/security; leave TLS.Enabled=false to negotiate no
	// TLS (unless the URI itself requests it).
	TLS security.TLSConfig `value:"${tls}"`

	// Addressing is the shared discovery-citation block: ServiceName resolves
	// the connection address through a discovery backend instead of the URI
	// hosts (mesh mode ignores it — the sidecar owns discovery+LB; it also
	// bypasses MongoDB's own replica-set/mongos topology discovery — the driver
	// dials whatever the naming service hands out), Discovery cites the backend
	// bean itself — there is no family-wide fallback. See discovery.Addressing
	// for the shared contract.
	discovery.Addressing

	// Scheme narrows discovery to endpoints of one transport scheme (e.g. "tls",
	// "https"). Empty (the default) returns every scheme; set it when a service
	// exposes both plain and secure instances and this client should reach only
	// one. Only consulted when ServiceName is set.
	Scheme string `value:"${scheme:=}"`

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

	// RetryWrites lifts the no-retry guard on write commands (insert, update,
	// delete, findAndModify, bulkWrite, create, drop). Off by default: the
	// driver's own retryable writes deduplicate on the server by txnNumber,
	// whereas a governance retry re-runs the call as a NEW command, so an
	// insert whose reply was lost would land twice. Turn it on only for writes
	// made idempotent by the caller, and own that guarantee.
	RetryWrites bool `value:"${retry-writes:=false}"`

	// The embedded [resilience.TimeoutRetry] is this instance's STATIC
	// timeout/retry baseline, seeded into the governance executor at
	// construction: the policy a command runs under when the pushed document
	// names no rule for this label — a pushed rule always wins, so this is the
	// "set a sensible default in config, adjust urgently through governance"
	// split. A leg left unset adopts the family's conservative floor for it,
	// field-wise (see [resilience.Conservative]) — no budget leg ever stays
	// open. Keys: timeout, connect-timeout, retry.* — the same shape
	// [discovery.Addressing] uses for its shared block.
	resilience.TimeoutRetry
}
