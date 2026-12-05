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

package StarterCassandra

import (
	"time"

	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
	"go-spring.org/cloud/security"
)

// Config defines the Cassandra/ScyllaDB client configuration. gocql speaks
// the CQL native protocol, which ScyllaDB also serves, so one starter covers
// both.
type Config struct {
	// Driver names the [Driver] bean that assembles this instance's client,
	// selected by bean name. Empty means the by-type Driver bean: a company's
	// bean when one is provided, otherwise the bundled [DefaultDriver].
	Driver string `value:"${driver:=?}"`

	// Hosts is the initial contact point list, e.g., "127.0.0.1". Entries
	// may carry a port ("host:9042"); the driver discovers the rest of the
	// cluster from these.
	Hosts []string `value:"${hosts}" expr:"len($) > 0"`

	// Keyspace is the default keyspace for the session. Leave empty to
	// connect without one (e.g. to run CREATE KEYSPACE first).
	Keyspace string `value:"${keyspace:=}"`

	// Username is the authenticator user. Both Username and Password must be
	// set together to enable PasswordAuthenticator.
	Username string `value:"${username:=}"`

	// Password is the authenticator password that pairs with Username.
	Password string `value:"${password:=}"`

	// Consistency is the default consistency level: any|one|two|three|
	// quorum|all|local-quorum|each-quorum|local-one. Default
	// "local-quorum".
	Consistency string `value:"${consistency:=local-quorum}" expr:"$ == '' || $ in ['any', 'one', 'two', 'three', 'quorum', 'all', 'local-quorum', 'each-quorum', 'local-one']"`

	// CQLVersion is the CQL dialect version (default "3.0.0").
	CQLVersion string `value:"${cql-version:=3.0.0}"`

	// TLS configures client-to-server TLS (security shared block).
	TLS security.TLSConfig `value:"${tls}"`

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
