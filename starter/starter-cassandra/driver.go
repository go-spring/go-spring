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

// driver.go is the "construction seam" concept of this starter: the Driver
// interface + the bundled DefaultDriver, which owns full session assembly
// (ClusterConfig, authenticator, consistency, TLS, timeouts).

package StarterCassandra

import (
	"context"
	"crypto/tls"
	"time"

	"github.com/gocql/gocql"
	"go-spring.org/cloud/discovery"
	"go-spring.org/cloud/governance/dataplane/outbound"
	"go-spring.org/stdlib/errutil"
)

// applyConnectTimeout maps the shared connect-timeout key onto gocql's static
// dial/connection-setup timeout. gocql's dial does not read the governance
// round context, so this is the only place the key can bound establishing a
// connection; zero leaves gocql's own default (11s).
func applyConnectTimeout(cfg *gocql.ClusterConfig, timeout time.Duration) {
	if timeout > 0 {
		cfg.ConnectTimeout = timeout
	}
}

// applyHostSelectionPolicy installs gocql's token-aware policy with RoundRobin
// as the fallback: a statement that carries routing information (partition key
// / token) goes straight to a replica that owns it, while statements without
// it and failover fall back to RoundRobin. A custom Driver can set its own
// HostSelectionPolicy (e.g. a shard-aware Scylla driver).
func applyHostSelectionPolicy(cfg *gocql.ClusterConfig) {
	cfg.PoolConfig.HostSelectionPolicy = gocql.TokenAwareHostPolicy(gocql.RoundRobinHostPolicy())
}

// Driver interface defines how to create a Cassandra client. It is a CONTAINER
// BEAN: the starter registers the bundled [DefaultDriver] unconditionally, and a
// company or umbrella starter may provide its own Driver bean (its constructor
// returns StarterCassandra.Driver) — the entry's ${driver} key decides which one
// a client is built through. A custom driver is a bean, so it may inject the
// configuration/beans it needs — e.g. company config bound from a properties
// file at wiring time.
//
// CreateClient returns the module's exported [Client] — the wrapper apps inject
// — not the raw *gocql.Session, so a driver takes part in the type the rest of
// the ecosystem sees and future wrapper capabilities are reachable from it. It
// returns the client COMPLETE: the wrapper derives its service label from the
// Config it is handed; runtime carries the container's facilities (see
// [outbound.Runtime]), which [NewClient] applies while building. Nothing
// patches the client afterwards.
//
// A driver must NOT probe the cluster. Construction is its whole job; the
// startup probe (Config.Ping) is the starter's lifecycle concern and runs in
// the bean constructor only AFTER CreateClient has returned the complete
// client, so it observes a fully assembled identity and governance path. A
// probe performed here would run before that, and would duplicate the one
// [HealthCheck] policy the starter and the Actuator indicator share.
//
// runtime is one object rather than a parameter per capability so this interface
// — which every company driver implements — stays stable as capabilities are
// added. A driver that has no use for one of its authorities simply ignores it.
//
// Every client under ${spring.cassandra} is built through the Driver bean its
// ${driver} key selects, and per-instance differences are expressed through
// [Config].
//
// name is the config entry's key (spring.cassandra.<name>), passed as an argument rather
// than carried on Config — Config stays a pure projection of the entry's
// properties, and the instance name is the map key, not a value in it. Every
// Driver constructor in this project takes it whether or not a given
// implementation uses it, so a custom driver always has the instance's
// identity at hand. name is OPAQUE to the driver: use it for logs, errors and
// labels, and pass it down to what it builds — but never branch on it.
// Per-instance differences belong in [Config]; picking another implementation
// belongs to the entry's ${driver} key.
type Driver interface {
	CreateClient(ctx context.Context, name string, config Config, runtime *outbound.Runtime) (*Client, error)
}

// DefaultDriver is the default implementation of the Driver interface.
type DefaultDriver struct{}

// CreateClient creates a new Cassandra client based on the provided
// configuration. It owns full session assembly — hosts, proxy address
// translation, PasswordAuthenticator, consistency level, timeouts, TLS — but
// not the startup probe, which is the
// starter's lifecycle concern (see newClient in starter.go). runtime is handed
// straight to [NewClient], so the returned client is complete.
func (DefaultDriver) CreateClient(ctx context.Context, name string, config Config, runtime *outbound.Runtime) (*Client, error) {
	hosts, resolve, err := contactPoints(ctx, config, runtime)
	if err != nil {
		return nil, err
	}
	consistency, err := parseConsistency(config.Consistency)
	if err != nil {
		return nil, err
	}
	cfg := gocql.NewCluster(hosts...)
	cfg.Port = config.Port
	cfg.Keyspace = config.Keyspace
	cfg.Consistency = consistency
	applyHostSelectionPolicy(cfg)
	// Query (Timeout) is NOT set here: gocql's own default (11s) is the floor
	// the instance runs on — a governed call's ctx deadline overrides it, so it
	// only bounds a call every policy layer stayed silent on.
	// ConnectTimeout is mapped from the shared connect-timeout key when set:
	// gocql's dial does not read the governance round context, so the static
	// dial/setup bound is the only way that key can take effect. Zero leaves
	// gocql's default (11s).
	applyConnectTimeout(cfg, config.ConnectTimeout)
	cfg.CQLVersion = config.CQLVersion
	if config.Username != "" {
		cfg.Authenticator = gocql.PasswordAuthenticator{Username: config.Username, Password: config.Password}
	}
	if config.Proxy {
		// The entry fronts the cluster; every address gocql discovers through
		// gossip is the cluster's internal one, so the session reaches the
		// cluster only through the proxy. contactPoints guaranteed exactly one
		// entry (Config.Validate / the resolved-count check).
		//
		// The entry is resolved on every topology refresh, so which source it
		// came from decides what "live" means: a discovery-routed entry follows
		// the backend's snapshot, a static one follows DNS. Neither needs the
		// session rebuilt.
		var entry proxyEntry
		if resolve != nil {
			entry = discoveryProxyEntry(resolve, config.Port)
		} else {
			entry, err = staticProxyEntry(hosts[0], config.Port, config.ProxyDNSTTL)
			if err != nil {
				return nil, err
			}
		}
		tr, err := newProxyTranslator(ctx, entry, config.ProxyResolveTimeout)
		if err != nil {
			return nil, err
		}
		cfg.AddressTranslator = tr
	}
	if config.TLS.Enabled {
		cfg.SslOpts = &gocql.SslOptions{
			Config: &tls.Config{
				ServerName:         config.TLS.ServerName,
				InsecureSkipVerify: config.TLS.InsecureSkipVerify,
			},
			CertPath:               config.TLS.CertFile,
			KeyPath:                config.TLS.KeyFile,
			CaPath:                 config.TLS.CAFile,
			EnableHostVerification: !config.TLS.InsecureSkipVerify,
		}
	}
	session, err := cfg.CreateSession()
	if err != nil {
		return nil, errutil.Explain(err, "cassandra: create session failed for %v", hosts)
	}
	// NewClient is the only way to build a Client: identity and governance are
	// both applied here, so the driver returns a client that is complete. The
	// resolved contact points replace the configured Hosts so the identity a
	// hand-built Config derives is the one the session actually runs on.
	config.Hosts = hosts
	return NewClient(session, config, runtime), nil
}

// contactPoints returns the addresses the session is seeded with. The address
// source is chosen once, at construction: a service-name entry resolves through
// the discovery backend it cites (mesh mode excepted — the sidecar owns
// discovery, so Hosts is dialed and ServiceName ignored); otherwise Hosts is
// used as configured.
//
// Resolution is seed resolution, not load balancing: gocql bootstraps the ring
// from any reachable contact point and owns every later address decision
// through its topology. Every non-disabled endpoint is passed, so no selection
// happens here at all; weight and health describe traffic eligibility, which is
// the driver's business once it has the ring.
//
// Two invariants are enforced here because only this function sees the actual
// set: there is at least one contact point (mesh mode with no Hosts would
// otherwise surface as a cryptic dial error), and proxy mode has exactly one
// (the address every discovered node is rewritten to).
// The returned resolver is non-nil exactly when the entry routes through
// in-process discovery; it is the live snapshot the proxy translator reads on
// every topology refresh (see discoveryProxyEntry).
func contactPoints(ctx context.Context, c Config, runtime *outbound.Runtime) ([]string, discovery.Resolver, error) {
	hosts := c.Hosts
	var resolve discovery.Resolver
	if runtime.UsesDiscovery(c.ServiceName) {
		var err error
		resolve, err = runtime.DiscoveryResolver(ctx, "cassandra", c.Discovery, c.ServiceName, c.Scheme)
		if err != nil {
			return nil, nil, err
		}
		eps, err := resolve(ctx)
		if err != nil {
			return nil, nil, errutil.Explain(err, "cassandra: resolve service %s", c.ServiceName)
		}
		hosts = make([]string, 0, len(eps))
		for _, ep := range eps {
			if !ep.Disabled {
				hosts = append(hosts, ep.Addr)
			}
		}
		if len(hosts) == 0 {
			return nil, nil, errutil.Explain(nil, "cassandra: service %s resolved no eligible endpoint", c.ServiceName)
		}
	}
	if len(hosts) == 0 {
		return nil, nil, errutil.Explain(nil, "cassandra: no contact point: set hosts (mesh mode ignores service-name, so the sidecar address must come from hosts)")
	}
	if c.Proxy && len(hosts) != 1 {
		return nil, nil, errutil.Explain(nil, "cassandra: proxy mode needs exactly one contact point, got %d (several proxy instances converge on one VIP/DNS name)", len(hosts))
	}
	return hosts, resolve, nil
}

// parseConsistency maps the config string onto gocql.Consistency.
func parseConsistency(s string) (gocql.Consistency, error) {
	switch s {
	case "", "local-quorum":
		return gocql.LocalQuorum, nil
	case "any":
		return gocql.Any, nil
	case "one":
		return gocql.One, nil
	case "two":
		return gocql.Two, nil
	case "three":
		return gocql.Three, nil
	case "quorum":
		return gocql.Quorum, nil
	case "all":
		return gocql.All, nil
	case "each-quorum":
		return gocql.EachQuorum, nil
	case "local-one":
		return gocql.LocalOne, nil
	default:
		return 0, errutil.Explain(nil, "cassandra: unknown consistency %q (want any|one|two|three|quorum|all|local-quorum|each-quorum|local-one)", s)
	}
}
