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

	"github.com/gocql/gocql"
	"go-spring.org/cloud/governance"
	"go-spring.org/stdlib/errutil"
)

// Driver interface defines how to create a Cassandra client. It is an OPTIONAL
// CONTAINER BEAN: a company or umbrella starter may provide its own Driver bean
// (its constructor returns StarterCassandra.Driver); when none is present,
// starter-cassandra falls back to the bundled [DefaultDriver] inside client
// assembly. A custom driver is a bean, so it may inject the configuration/beans
// it needs — e.g. company config bound from a properties file at wiring time.
//
// CreateClient returns the module's exported [Client] — the wrapper apps inject
// — not the raw *gocql.Session, so a driver takes part in the type the rest of
// the ecosystem sees and future wrapper capabilities are reachable from it. It
// returns the client COMPLETE: the wrapper derives its service label from the
// Config it is handed; center carries the container's facilities (see
// [governance.Runtime]), which [NewClient] applies while building. Nothing
// patches the client afterwards.
//
// center is one object rather than a parameter per capability so this interface
// — which every company driver implements — stays stable as capabilities are
// added. A driver that has no use for one of its authorities simply ignores it.
//
// At most one Driver bean is expected per process; every client under
// ${spring.cassandra} is built through it, and per-instance differences are
// expressed through [Config].
type Driver interface {
	CreateClient(ctx context.Context, c Config, runtime *governance.Runtime) (*Client, error)
}

// DefaultDriver is the default implementation of the Driver interface.
type DefaultDriver struct{}

// CreateClient creates a new Cassandra client based on the provided
// configuration. It owns full session assembly — hosts, PasswordAuthenticator,
// consistency level, timeouts, TLS — but not the startup probe, which is the
// starter's lifecycle concern (see newClient in starter.go). center is handed
// straight to [NewClient], so the returned client is complete.
func (DefaultDriver) CreateClient(ctx context.Context, c Config, runtime *governance.Runtime) (*Client, error) {
	consistency, err := parseConsistency(c.Consistency)
	if err != nil {
		return nil, err
	}
	cfg := gocql.NewCluster(c.Hosts...)
	cfg.Keyspace = c.Keyspace
	cfg.Consistency = consistency
	// Query (Timeout) and ConnectTimeout are NOT set here: the gocql driver's
	// own defaults (11s each, gocql cluster.go NewCluster) are the floors the
	// instance runs on — a governed call's ctx deadline overrides them, so
	// they only bound a call every policy layer stayed silent on.
	cfg.CQLVersion = c.CQLVersion
	if c.Username != "" {
		cfg.Authenticator = gocql.PasswordAuthenticator{Username: c.Username, Password: c.Password}
	}
	if c.TLS.Enabled {
		cfg.SslOpts = &gocql.SslOptions{
			Config: &tls.Config{
				ServerName:         c.TLS.ServerName,
				InsecureSkipVerify: c.TLS.InsecureSkipVerify,
			},
			CertPath:               c.TLS.CertFile,
			KeyPath:                c.TLS.KeyFile,
			CaPath:                 c.TLS.CAFile,
			EnableHostVerification: !c.TLS.InsecureSkipVerify,
		}
	}
	session, err := cfg.CreateSession()
	if err != nil {
		return nil, errutil.Explain(err, "cassandra: create session failed for %v", c.Hosts)
	}
	// NewClient is the only way to build a Client: identity and governance are
	// both applied here, so the driver returns a client that is complete.
	return NewClient(session, c, runtime), nil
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
