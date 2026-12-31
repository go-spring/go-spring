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

// Package StarterNeo4j provides a Neo4j client on top of
// github.com/neo4j/neo4j-go-driver/v5. Blank-importing this package registers,
// per entry under the "spring.neo4j" prefix, a *Client bean named after the
// entry and, unless "health" is false, a health.Indicator bean named
// "neo4j:<name>".
//
// [Config] is the per-entry block: "uri" (required; its scheme selects routing
// and encryption), credentials ("username", "password", "realm"), the pool
// ("max-connection-pool-size", "max-connection-lifetime"), the "tls" block for
// the encrypted schemes, "service-name" / "discovery" / "scheme" for resolving
// the routing seed through service discovery, "ping" / "ping-timeout", "health"
// and the embedded timeout/retry baseline. [Config.Validate] rejects
// "service-name" paired with a direct scheme, where the resolved seed would be
// pinned. An entry's "driver" key names the [Driver] bean that assembles the
// client; the bundled [DefaultDriver] is registered unconditionally, and
// "spring.neo4j.default-driver" is the family-level default for that key.
//
// [Client], [Session], [Transaction], [ExplicitTransaction] and [Result] are
// wrapper types: nothing is embedded, and every governed method places its
// driver call inside the governance chain; the raw driver, session and result
// stay reachable through Raw(). The driver exposes no per-command hook, so the
// wrapper is the only seam. Addressing is not per call: routing across a
// cluster is the driver's own. A call inside a transaction and a result fetch
// are never retried; an auto-commit statement follows the configured policy.
// Construction requires an *outbound.Runtime.
package StarterNeo4j

import (
	"context"

	"go-spring.org/cloud/actuator/health"
	"go-spring.org/cloud/governance/dataplane/outbound"
	"go-spring.org/log"
	"go-spring.org/spring/conf"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/starter"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/flatten"
	"go-spring.org/stdlib/netutil"
)

func init() {
	// Component declares what this starter contributes.
	starter.Component("neo4j",
		starter.Kind("neo4j"),
		starter.Claims("${spring.neo4j}", ""),
		starter.Config[Config](),
	)
	// The bundled driver is a DEFAULT bean, not a nil fallback: it is registered
	// unconditionally, so the ctor below can require one — under gs the Driver is
	// never nil. Which Driver an instance uses is the config's call: an application
	// that contributes its own names it in the entry's ${driver} key; nothing is
	// displaced implicitly.
	gs.Provide(func() Driver { return DefaultDriver{} }).Name("DefaultDriver")

	// Register one Neo4j client per entry under "${spring.neo4j}". The prefix
	// names the implementation, so every entry is an instance and no `backend`
	// discriminator is needed. A gs.Module is used so
	// each instance's neo4j.DriverWithContext bean can be paired with a
	// health.Indicator registered under the same name — and to attach the
	// file:line of this registration to the bean for diagnostics.
	gs.Module(gs.OnProperty("spring.neo4j"), func(ctx context.Context, r gs.BeanProvider, p flatten.Storage) error {
		// `default-driver` is the one family-level key beside the entries: hidden
		// from the binder through this Storage view, it reaches the entries as
		// the `driver` tag's default.
		p = flatten.WithoutMapKeys(p, "spring.neo4j", []string{"default-driver"})
		return conf.BindEach(p, "${spring.neo4j}", func(name string, c Config) error {
			// newClient reads the authorities off the injected runtime and hands the
			// runtime straight to the driver, which passes it to [NewClient] — so the
			// client is assembled complete in one step. The wrapper bean owns the
			// resulting resilience executor and Close tears it down. The entry's
			// ${discovery} label is bound directly on the config (there is no family-wide
			// fallback); the driver resolves it against the runtime's discovery directory.
			// The Driver param (index 3) is selected by the entry's ${driver} key: unset
			// → the single Driver bean (an error when more than one is registered — then
			// name the one to use); set → that bean name, and naming a bean that does not
			// exist fails loud.
			r.Provide(newClient, gs.IndexArg(0, gs.ContextArg()),
				gs.IndexArg(1, gs.ValueArg(name)),
				gs.IndexArg(2, gs.ValueArg(c)),
				gs.IndexArg(3, gs.TagArg(c.Driver)),
				// The runtime is the family's sole injection point: it hands
				// out the resilience/fault/loadbalance authorities.
			).Name(name).Destroy((*Client).Close)
			// Contribute a health indicator for this instance, injecting the
			// wrapper just registered above by name. Its probe only calls
			// HealthCheck (see health.go). Skipped when c.Health is false.
			if c.Health {
				r.Provide(func(w *Client) *health.Indicator {
					return &health.Indicator{Name: "neo4j:" + name, Probe: func(ctx context.Context) error {
						return HealthCheck(ctx, w)
					}}
				}, gs.TagArg(name)).Name("neo4j:" + name)
			}
			return nil
		})
	})
}

// newClient is the gs entry: it dispatches to the injected Driver — the required
// assembly Driver bean, which the container always supplies (the bundled
// DefaultDriver is registered unconditionally) — and the driver owns the full
// assembly. When c.Ping is set, connectivity is verified after the driver is
// built so that misconfiguration or an unreachable server fails fast at startup
// rather than on first query; the probe is off by default, so a server that is
// not up yet does not block startup.
//
// Observability note: the neo4j-go-driver speaks the binary Bolt protocol and
// ships no official OpenTelemetry instrumentation, nor a command-monitor hook
// comparable to the SQL/MongoDB drivers, so there is no transparent seam that
// sees every request. The wrapper types (client.go, result.go) are therefore
// the seam: every method builds its operation's semantic identity and passes it
// explicitly to the executor through [run]; the resilience layer — installed by
// [NewClient] — is what emits the span, the db.client.* metrics and the access
// log from that identity. Only calls made through the Raw() methods bypass it.
//
// When in-process discovery applies (a service name is set and the process is
// not in mesh mode), the driver builds a Resolver against the backend the
// entry's ${discovery} label names, looked up in the runtime's discovery
// directory, picks one eligible endpoint, and splices its address into the URI
// host. That is seed resolution, not client-side load balancing: the driver
// builds one pool over the seed and owns every later server choice through its
// routing table. What does keep following the naming service is the driver's
// AddressResolver hook — consulted as a fallback after the seeded router fails
// — installed by CreateClient over the same resolver, which is how a routing
// client re-finds the cluster after the seeded host disappears. In mesh mode
// the sidecar owns discovery+LB, so the URI is used unchanged.
// Config.Validate rejects service-name with a direct (bolt) scheme, where the
// seed would be pinned forever. See Config.ServiceName.
//
// The entry's ${discovery} label is bound directly on the config (there is no
// family-wide fallback); the driver resolves the backend it names itself.
//
// runtime carries the container's facilities — the family's sole injection
// point. The ctor hands it straight to the driver, which passes it to
// [NewClient] — so the client is assembled complete in one step, with the
// resilience manager required: the container supplies it via the runtime, so a
// runtime without one fails at construction.
func newClient(cp context.Context, name string, c Config, d Driver, runtime *outbound.Runtime) (*Client, error) {
	displayURI := netutil.RedactURL(c.URI)
	log.Debug(cp, log.TagAppDef, "creating neo4j client", func() []log.Field {
		return []log.Field{
			log.String("uri", displayURI),
			log.String("service_name", c.ServiceName),
		}
	})

	// d owns the assembly and returns the client complete. Under gs the Driver is
	// never nil: the bundled DefaultDriver is registered unconditionally.
	client, err := d.CreateClient(cp, name, c, runtime)
	if err != nil {
		log.Error(cp, log.TagAppDef, err, "neo4j: create client failed",
			log.String("uri", displayURI),
			log.String("service_name", c.ServiceName))
		return nil, errutil.Explain(err, "failed to create neo4j client")
	}
	// The Driver returned the client complete — identity and governance both
	// applied while it was built. There is no Init hook and nothing else runs
	// after this — the bean is complete when this ctor returns.
	// Fail fast: verify the server is reachable before handing out the driver.
	// HealthCheck goes straight to the raw driver on purpose: it is a
	// connectivity check, not business traffic, so it must not open a span or
	// spend limiter/breaker budget. A failure abandons the client, so release
	// what was just applied. Off by default (c.Ping): a server that is not up
	// yet must not block startup.
	if c.Ping {
		vctx, cancel := context.WithTimeout(cp, c.PingTimeout)
		defer cancel()
		if err := HealthCheck(vctx, client); err != nil {
			log.Error(cp, log.TagAppDef, err, "neo4j: verify connectivity failed",
				log.String("uri", displayURI),
				log.String("service_name", c.ServiceName))
			_ = client.Close()
			return nil, errutil.Explain(err, "failed to verify neo4j connectivity: %s", displayURI)
		}
	}
	log.Info(cp, log.TagAppDef, "create neo4j client success",
		log.String("uri", displayURI),
		log.String("service_name", c.ServiceName))
	return client, nil
}
