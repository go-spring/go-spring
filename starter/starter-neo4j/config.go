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
// ${spring.neo4j}.*.

package StarterNeo4j

import (
	"net/url"
	"time"

	"go-spring.org/cloud/discovery"
	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
	"go-spring.org/cloud/security"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/netutil"
)

// Config defines Neo4j connection configuration.
type Config struct {
	// Driver names the [Driver] bean that assembles this instance's client,
	// selected by bean name. An entry that does not set it inherits the family-level
	// `spring.neo4j.default-driver` (set once for every entry — the form an
	// organization's baseline uses for "all our instances share a driver"); an
	// empty value means the single Driver bean in the container — fine while
	// the bundled [DefaultDriver] is the only one, an error once the
	// application contributes its own. Naming a bean that does not exist fails
	// construction.
	Driver string `value:"${driver:=${spring.neo4j.default-driver:=}}"`

	// URI is the Neo4j connection URI, e.g., "neo4j://127.0.0.1:7687" or
	// "bolt://127.0.0.1:7687". The scheme selects routing and encryption.
	URI string `value:"${uri}" expr:"$ != ''"`

	// Username is the Neo4j username. When empty, the client connects with no
	// authentication.
	Username string `value:"${username:=}"`

	// Password is the Neo4j password, default is empty.
	Password string `value:"${password:=}"`

	// Realm is the authentication realm, default is empty.
	Realm string `value:"${realm:=}"`

	// MaxConnectionPoolSize is the maximum number of connections per host held
	// by the connection pool.
	MaxConnectionPoolSize int `value:"${max-connection-pool-size:=100}"`

	// MaxConnectionLifetime is the maximum amount of time a connection can be
	// reused before it is retired, e.g., "1h".
	MaxConnectionLifetime time.Duration `value:"${max-connection-lifetime:=1h}"`

	// TLS configures certificate trust for the encrypted URI schemes ("bolt+s",
	// "bolt+ssc", "neo4j+s", "neo4j+ssc"). Encryption and peer verification are
	// selected by the URI scheme and the dialed host: tls.enabled is a
	// placeholder, and tls.server-name / tls.insecure-skip-verify are rejected
	// by [Config.Validate] because the driver rewrites both per connection
	// ("+ssc" is the only way to skip verification). Only ca-file and
	// cert-file/key-file take effect, customizing the trust store and the client
	// certificate; they are ignored for the plaintext "bolt"/"neo4j" schemes.
	TLS security.TLSConfig `value:"${tls}"`

	// ServiceName resolves the routing driver's seed address through a registered
	// discovery backend instead of the URI host, and keeps the resolver behind
	// the driver's AddressResolver fallback so a routing client can re-find the
	// cluster. It requires a routing URI scheme ("neo4j", "neo4j+s",
	// "neo4j+ssc") — see [Config.Validate]: with a direct scheme the driver
	// builds one pool over one address and never asks discovery again, so a
	// service name there would silently pin the first resolved address.
	//
	// Discovery here is not client-side load balancing: the driver owns server
	// selection for the lifetime of the pool (routing table + its own
	// least-penalty choice). For a cluster, or a single instance (which exposes
	// a routing table since Neo4j 4.0), that is the right layer. Independent
	// instances published under one name are NOT balanced by the driver; use a
	// VIP/L4 in front of them or join them into a cluster.
	//
	// Addressing is the shared discovery-citation block (see discovery.Addressing
	// for the shared contract); the family-specific caveats above the fields it
	// replaced still apply. Discovery is cited by the entry itself — there is no
	// family-wide fallback.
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

	// RetryWrites lifts the no-retry guard on auto-commit statements. Off by
	// default: an auto-commit statement may write, and a governance retry
	// re-runs it as a new query, so a write whose reply was lost could execute
	// twice. Managed and explicit transactions are never retried regardless.
	// Turn it on only for statements made idempotent by the caller, and own
	// that guarantee.
	RetryWrites bool `value:"${retry-writes:=false}"`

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

// Validate parses the URI and enforces the scheme × service-name contract at
// bind time. Discovery
// keeps following the naming service only through the routing driver's
// AddressResolver, so a service name is meaningful only with a routing URI
// scheme ("neo4j", "neo4j+s", "neo4j+ssc"). A direct scheme ("bolt", "bolt+s",
// "bolt+ssc") pins the one address the driver was built with and never
// consults discovery again; pairing it with a service name would silently make
// the resolved address permanent, so the pair is rejected here rather than
// degraded.
//
// A direct address stays valid — a VIP, a sidecar, or a single instance just
// carries its address in the URI and leaves service-name unset. The URI is
// parsed at bind time either way, so a malformed one fails here instead of at
// construction.
//
// It also rejects tls.server-name and tls.insecure-skip-verify: the driver
// rewrites both from the dialed host and the URI scheme on every connection, so
// these shared-block keys cannot take effect here; failing at bind time beats
// accepting a config that is silently ignored ("+ssc" is the way to skip
// verification).
func (c Config) Validate() error {
	if c.TLS.ServerName != "" {
		return errutil.Explain(nil,
			"neo4j: tls.server-name does not apply: the driver uses the dialed host as the server name; drop tls.server-name")
	}
	if c.TLS.InsecureSkipVerify {
		return errutil.Explain(nil,
			"neo4j: tls.insecure-skip-verify does not apply: skip verification with a +ssc URI scheme instead")
	}
	u, err := url.Parse(c.URI)
	if err != nil {
		return errutil.Explain(netutil.RedactURLInError(err, c.URI), "neo4j: parse uri %q", netutil.RedactURL(c.URI))
	}
	if c.ServiceName == "" {
		return nil
	}
	switch u.Scheme {
	case "neo4j", "neo4j+s", "neo4j+ssc":
		return nil
	}
	return errutil.Explain(nil,
		"neo4j: service-name requires a routing uri scheme (neo4j, neo4j+s, neo4j+ssc), got %q; drop service-name to dial the configured address directly, or switch the scheme",
		u.Scheme)
}
