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

// Package StarterCassandra provides a Cassandra / ScyllaDB client on top of
// github.com/gocql/gocql. Blank-importing this package registers, per entry
// under the "spring.cassandra" prefix, a *Client bean named after the entry
// and, unless "health" is false, a health.Indicator bean named
// "cassandra:<name>".
//
// [Config] is the per-entry block: contact points ("hosts" plus "port", or
// "service-name" through service discovery), the proxy rewrite ("proxy",
// "proxy-dns-ttl", "proxy-resolve-timeout"), "keyspace", credentials,
// "consistency", "cql-version", the "tls" block, "ping" / "ping-timeout",
// "health" and the embedded timeout/retry baseline. An entry's "driver" key
// names the [Driver] bean that assembles the client; the bundled
// [DefaultDriver] is registered unconditionally, and
// "spring.cassandra.default-driver" is the family-level default for that key.
//
// *Client holds the raw *gocql.Session privately. Query, Bind and NewBatch
// return [Query] and [Batch], whose Exec, Iter and Scan variants run through
// the governance executor; [Iterator] fetches every further page as a governed
// call. The session knobs and metadata calls are plain forwards. Construction
// requires an *outbound.Runtime; "ping" opts into a startup probe that shares
// [HealthCheck] with the indicator.
package StarterCassandra

import (
	"context"
	"strings"

	"go-spring.org/cloud/actuator/health"
	"go-spring.org/cloud/governance/dataplane/outbound"
	"go-spring.org/log"
	"go-spring.org/spring/conf"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/starter"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/flatten"
)

// accessTag is the static log tag for the cassandra access log. It is registered
// here, at package init, because a tag must exist before the framework's first
// property refresh — see [log.RegisterTag].
var accessTag = log.RegisterAppTag("cassandra", "access")

func init() {
	// Component declares what this starter contributes. The prefix names the
	// concrete client, so the claim carries no backend value.
	starter.Component("cassandra",
		starter.Kind("cassandra"),
		starter.Claims("${spring.cassandra}", ""),
		starter.Config[Config](),
	)
	// The bundled driver is a DEFAULT bean, not a nil fallback: it is registered
	// unconditionally, so the ctor below can require one — under gs the Driver
	// is never nil. Which Driver an instance uses is the config's call — see
	// [Config.Driver]; nothing is displaced implicitly.
	gs.Provide(func() Driver { return DefaultDriver{} }).Name("DefaultDriver")

	// Register one Cassandra client per entry under "${spring.cassandra}". The
	// prefix names the implementation, so no `backend` discriminator is needed:
	// every key is an instance except the family-level `default-driver`, which
	// is hidden from the binder through a Storage view and reaches the entries
	// as the `driver` tag's default. A gs.Module is used
	// so each instance's *Client bean can be paired with a health.Indicator
	// registered under the same name — and to attach the file:line of this
	// registration to the bean for diagnostics.
	gs.Module(gs.OnProperty("spring.cassandra"), func(ctx context.Context, r gs.BeanProvider, p flatten.Storage) error {
		p = flatten.WithoutMapKeys(p, "spring.cassandra", []string{"default-driver"})
		return conf.BindEach(p, "${spring.cassandra}", func(name string, c Config) error {
			// The ctor reads the authorities off the injected runtime and
			// hands them to the Driver, which passes them to NewClient — so the client is assembled
			// complete in one step, and Destroy tears the executor down.
			// The Driver param (index 3) is selected by the entry's ${driver}:
			// "" → the single Driver bean (an error when more than one is
			// registered — then name the one to use); set → that bean name, and
			// naming a bean that does not exist fails loud.
			r.Provide(newClient, gs.IndexArg(0, gs.ContextArg()),
				gs.IndexArg(1, gs.ValueArg(name)),
				gs.IndexArg(2, gs.ValueArg(c)),
				gs.IndexArg(3, gs.TagArg(c.Driver)),
				// The runtime is the family's sole injection point: it hands
				// out the resilience/fault/loadbalance authorities.
			).Name(name).Destroy((*Client).Close)
			// Contribute a health indicator for this instance, injecting the
			// client just registered above by name. The probe delegates to
			// HealthCheck, which goes straight to the raw session. Skipped when
			// c.Health is false.
			if c.Health {
				r.Provide(func(w *Client) *health.Indicator {
					return &health.Indicator{Name: "cassandra:" + name, Probe: func(ctx context.Context) error {
						return HealthCheck(ctx, w)
					}}
				}, gs.TagArg(name)).Name("cassandra:" + name)
			}
			return nil
		})
	})
}

// contactTarget names what the client talks to, for diagnostics: the resolved
// service when discovery owns the addresses, the configured hosts otherwise.
func contactTarget(c Config) string {
	if c.ServiceName != "" {
		return "service " + c.ServiceName
	}
	return "cluster " + strings.Join(c.Hosts, ",")
}

// newClient creates a new Cassandra client based on the provided
// configuration, wrapped so every statement declares its identity (see
// [GuardQuery.op]) and flows through the governance guard.
//
// runtime is the family's sole injection point. The wiring injects it by type
// and it is required: a container without an *outbound.Runtime bean, or without
// the authorities it autowires, fails at construction. The ctor hands it to the
// driver, which passes it to [NewClient] — so the client is assembled complete
// in one step, with governance applied.
func newClient(ctx context.Context, name string, c Config, d Driver, runtime *outbound.Runtime) (*Client, error) {
	log.Debug(ctx, log.TagAppDef, "creating cassandra client", func() []log.Field {
		fields := []log.Field{log.Strings("hosts", c.Hosts)}
		if c.ServiceName != "" {
			fields = append(fields, log.String("service_name", c.ServiceName))
		}
		return append(fields, log.String("keyspace", c.Keyspace), log.String("driver", c.Driver))
	})

	if (c.Username == "") != (c.Password == "") {
		return nil, errutil.Explain(nil, "cassandra username and password must be set together")
	}

	// When in-process discovery owns the contact points, a configured hosts
	// list can never take effect — say so instead of dropping it silently. (In
	// mesh mode the sidecar owns discovery, so the service-name is the one
	// ignored; that is the documented, shared-config case and stays quiet.)
	if runtime.UsesDiscovery(c.ServiceName) && len(c.Hosts) > 0 {
		log.Warn(ctx, log.TagAppDef, "cassandra: hosts is ignored for an instance with a service-name: contact points are resolved via service discovery",
			log.String("service_name", c.ServiceName))
	}

	client, err := d.CreateClient(ctx, name, c, runtime)
	if err != nil {
		return nil, err
	}
	// The Driver returned the client complete — identity and governance both
	// applied while it was built. There is no Init hook and nothing else runs
	// after this — the bean is complete when this ctor returns.
	// Fail fast: probe the cluster once at startup so misconfiguration or an
	// unreachable cluster surfaces during boot rather than on first use. The
	// probe is [HealthCheck] — the same single health implementation the
	// Actuator indicator uses — which goes straight to the raw session on
	// purpose: it is a connectivity check, not business traffic, so it must not
	// open a span or spend limiter/breaker budget. A failure abandons the
	// client, so release what was just applied. The probe is opt-in (c.Ping):
	// it adds an explicit HealthCheck bounded by PingTimeout on top of the
	// session's own connect. gocql already dials and discovers the protocol
	// in CreateSession, so an unreachable cluster fails or blocks construction
	// even with Ping off.
	if c.Ping {
		pctx, cancel := context.WithTimeout(ctx, c.PingTimeout)
		defer cancel()
		if err := HealthCheck(pctx, client); err != nil {
			log.Error(ctx, log.TagAppDef, err, "cassandra: startup probe failed")
			_ = client.Close()
			return nil, errutil.Explain(err, "failed to reach cassandra %s", contactTarget(c))
		}
	}
	logOpts := []log.Field{log.Strings("hosts", c.Hosts), log.String("driver", c.Driver)}
	if c.ServiceName != "" {
		logOpts = append(logOpts, log.String("service_name", c.ServiceName))
	}
	log.Info(ctx, log.TagAppDef, "init cassandra client success", logOpts...)
	return client, nil
}
