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

	"go-spring.org/cloud/discovery"
	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
	"go-spring.org/cloud/security"
	"go-spring.org/stdlib/errutil"
)

// Config defines the Cassandra/ScyllaDB client configuration. gocql speaks
// the CQL native protocol, which ScyllaDB also serves, so one starter covers
// both.
type Config struct {
	// Driver names the [Driver] bean that assembles this instance's client, selected by
	// bean name. An entry that does not set it inherits the family-level
	// `spring.cassandra.default-driver` (set once for every entry — the form an
	// organization's baseline uses for "all our clients share a driver"); an
	// empty value means the single Driver bean in the container — fine while
	// the bundled [DefaultDriver] is the only one, an error once the
	// application contributes its own. Naming a bean that does not exist fails
	// construction.
	Driver string `value:"${driver:=${spring.cassandra.default-driver:=}}"`

	// Addressing routes the entry through service discovery instead of the
	// fixed host list: service-name names the thing to resolve, discovery
	// names the backend bean that resolves it. Empty service-name means direct
	// addressing.
	//
	// Whether the entry resolves through discovery or carries Hosts, the
	// addresses are the session's initial CONTACT POINTS, not a server list:
	// gocql bootstraps the ring from any reachable one and owns topology from
	// there. Discovery is consulted at construction for that seed list and the
	// call path never touches it; in proxy mode ([Proxy]) the entry is
	// additionally re-resolved on gocql's topology refresh, so a snapshot
	// change converges without rebuilding the session (see
	// [discoveryProxyEntry]). See [contactPoints].
	discovery.Addressing

	// Scheme narrows discovery to endpoints of one transport scheme (e.g.
	// "tls"), so a service exposing several schemes resolves the set this
	// instance can speak. Only consulted when ServiceName is set.
	Scheme string `value:"${scheme:=}"`

	// Hosts is the initial contact point list, e.g., "127.0.0.1". Entries
	// may carry a port ("host:9042"); the driver discovers the rest of the
	// cluster from these. Set either Hosts or ServiceName: a service-name
	// entry resolves its contact points through discovery and Hosts is not
	// consulted (in mesh mode the reverse holds — the sidecar owns discovery,
	// so ServiceName is ignored and Hosts must carry its address). In proxy
	// mode ([Proxy]) the single entry here is the proxy entry, not a
	// Cassandra node.
	Hosts []string `value:"${hosts:=}"`

	// Port is the port used for contact points and the proxy entry that do not
	// carry one in their address. An entry with an explicit "host:port" always
	// wins; this default mirrors gocql's own ClusterConfig.Port and is handed
	// to it. Set it once for deployments on a non-standard port instead of
	// repeating the port on every entry.
	Port int `value:"${port:=9042}" expr:"$ > 0 && $ < 65536"`

	// Proxy declares that Hosts names a proxy entry rather than Cassandra
	// nodes. A cluster behind a proxy advertises internal node addresses
	// through gossip (system.local / system.peers) that the application cannot
	// reach, so every address the driver discovers is rewritten to the single
	// entry in Hosts before it dials. The ring keeps one node per host ID, so
	// every node stays selectable; selection follows the driver's
	// HostSelectionPolicy (token-aware with a RoundRobin fallback by default —
	// a custom Driver may replace it). Only the physical address collapses onto
	// the proxy (a transparent L4 proxy forwards to whichever node the driver
	// chose, losing that node's data locality but not correctness).
	//
	// The flag is static: it describes what the entry IS, not a runtime state,
	// so it never changes after construction. True requires exactly one
	// contact point — one Hosts entry, or one endpoint from ServiceName; several
	// proxy instances converge on one VIP or DNS name instead of being listed
	// separately.
	//
	// Where the address comes from is orthogonal: Hosts and ServiceName are the
	// two sources, and the user states here whether the resulting entry is a
	// proxy. The decision is never inferred from the source.
	Proxy bool `value:"${proxy:=false}"`

	// ProxyDNSTTL is how long a resolved proxy NAME is reused before it is
	// looked up again. gocql asks for a translation once per discovered host on
	// every topology refresh, so the cache keeps one refresh from turning into
	// one DNS query per host; it also bounds how fast a DNS switch converges.
	// The discovery source is not affected — its snapshot freshness belongs to
	// the backend, and caching it here would give the same data a second owner.
	// 0 disables caching: every translation re-resolves.
	ProxyDNSTTL time.Duration `value:"${proxy-dns-ttl:=30s}" expr:"int($) >= 0"`

	// ProxyResolveTimeout bounds one resolution of the proxy entry — a DNS
	// lookup or a discovery snapshot read. Translate has no context of its own,
	// so this is the budget the translator supplies; it runs on gocql's
	// topology refresh, never on the statement path.
	ProxyResolveTimeout time.Duration `value:"${proxy-resolve-timeout:=1s}" expr:"int($) > 0"`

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

	// Ping enables an explicit startup connectivity probe: when true the
	// constructor runs HealthCheck once, bounded by PingTimeout, and fails
	// startup if the cluster is unreachable. Default is false. Note that
	// gocql's NewSession already connects and discovers the protocol while
	// the session is being built (bounded by gocql's ClusterConfig.ConnectTimeout:
	// the kit's `connect-timeout` maps onto it when set, otherwise gocql's 11s
	// default applies), so an unreachable cluster fails or blocks construction
	// regardless of Ping; Ping adds a starter-owned health query on top of that.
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

	// RetryWrites lifts the no-retry guard on statements run through Exec
	// (including ones not marked [Query.Idempotent]). Off by default: a
	// governance retry re-runs the statement, so a write whose reply was lost
	// could execute twice. CAS and batch executions are never retried
	// regardless. Turn it on only for writes made idempotent by the caller, and
	// own that guarantee.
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

// Validate enforces the cross-field rules the tag expressions cannot express.
// It is the conf.Validator hook, so conf.BindEach runs it as the entry binds.
//
// The address-source rule: an entry needs at least one source. A service-name
// entry validates here even with no Hosts because its contact points come from
// discovery; mesh mode, where ServiceName is ignored, is a runtime fact the
// configuration cannot see, so [contactPoints] enforces "Hosts present" there.
//
// The proxy rule: proxy mode rewrites every discovered address to ONE entry, so
// it needs exactly one contact point. For static Hosts that is checkable here;
// for discovery the resolved count is only known at construction and
// [contactPoints] enforces it.
func (c Config) Validate() error {
	if (c.Username == "") != (c.Password == "") {
		return errutil.Explain(nil, "cassandra username and password must be set together")
	}
	if c.ServiceName == "" && len(c.Hosts) == 0 {
		return errutil.Explain(nil, "cassandra: set hosts, or set service-name to resolve them through discovery")
	}
	if c.Proxy && c.ServiceName == "" && len(c.Hosts) != 1 {
		return errutil.Explain(nil, "cassandra: proxy mode needs exactly one hosts entry (the proxy), got %d", len(c.Hosts))
	}
	return nil
}
