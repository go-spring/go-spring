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

// Package StarterElasticsearch provides an Elasticsearch client on top of
// github.com/elastic/go-elasticsearch/v8. Blank-importing this package
// registers, per entry under the "spring.elasticsearch" prefix, a *Client bean
// named after the entry and, unless "health" is false, a health.Indicator bean
// named "elasticsearch:<name>".
//
// [Config] is the per-entry block: at least one of "addresses", "cloud-id" or
// "service-name" names the cluster; the rest covers credentials ("username" /
// "password", "api-key", "service-token"), "certificate-fingerprint",
// "discovery-scheme", "compress-request-body", "enable-metrics",
// "enable-debug-logger", "ping" / "ping-timeout", "health" and the embedded
// timeout/retry baseline. An entry's "driver" key names the [Driver] bean that
// assembles the client; the bundled [DefaultDriver] is registered
// unconditionally, and "spring.elasticsearch.default-driver" is the
// family-level default for that key.
//
// *Client embeds the raw *elasticsearch.Client, so its whole API tree promotes
// unchanged. Governance and request naming ride the client's HTTP transport,
// which [NewClient] installs through a swappable transport; every promoted call
// goes through it. [Client.SetTransportWrapper] adds a layer outside that
// stack. The library's own retry is disabled; the governance retry is the only
// one. Construction requires an *outbound.Runtime.
package StarterElasticsearch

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

// accessTag is the static log tag for the elasticsearch access log. It is
// registered here, at package init, because a tag must exist before the
// framework's first property refresh — see [log.RegisterTag].
var accessTag = log.RegisterAppTag("elasticsearch", "access")

func init() {
	// Component declares what this starter contributes.
	starter.Component("elasticsearch",
		starter.Kind("elasticsearch"),
		starter.Claims("${spring.elasticsearch}", ""),
		starter.Config[Config](),
	)
	// The bundled driver is a DEFAULT bean, not a nil fallback: it is registered
	// unconditionally, so the ctor below can require one — under gs the Driver
	// is never nil. Which Driver an instance uses is the config's call: an
	// application that contributes its own names it in the entry's ${driver}
	// key; nothing is displaced implicitly.
	gs.Provide(func() Driver { return DefaultDriver{} }).Name("DefaultDriver")

	// Register one Elasticsearch client per entry under
	// "${spring.elasticsearch}". The prefix names the implementation, so every
	// entry is an instance and no `backend` discriminator is needed. A
	// gs.Module is used so each instance's *Client bean
	// can be paired with a health.Indicator registered under the same name — and
	// to attach the file:line of this registration to the bean for diagnostics.
	gs.Module(gs.OnProperty("spring.elasticsearch"), func(ctx context.Context, r gs.BeanProvider, p flatten.Storage) error {
		// `default-driver` is the one family-level key beside the entries: hidden
		// from the binder through this Storage view, it reaches the entries as
		// the `driver` tag's default.
		p = flatten.WithoutMapKeys(p, "spring.elasticsearch", []string{"default-driver"})
		return conf.BindEach(p, "${spring.elasticsearch}", func(name string, c Config) error {
			// The wrapper bean is assembled complete by the ctor: identity and
			// governance are applied while the Driver builds it, and Close tears
			// down the executor. The entry's ${discovery} label is bound directly
			// on the config (there is no family-wide fallback) and resolved against
			// the runtime's discovery directory.
			// The Driver param (index 3) is selected by the entry's ${driver} key:
			// unset → the single Driver bean (an error when more than one is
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
			// client just registered above by name. Skipped when c.Health is
			// false.
			if c.Health {
				r.Provide(func(w *Client) *health.Indicator {
					return &health.Indicator{Name: "elasticsearch:" + name, Probe: func(ctx context.Context) error {
						return HealthCheck(ctx, w)
					}}
				}, gs.TagArg(name)).Name("elasticsearch:" + name)
			}
			return nil
		})
	})
}

// newClient creates a new Elasticsearch client based on the provided
// configuration, wrapped so every request declares its identity on the transport
// chain and then flows through the resilience round-tripper, which emits the one
// span, the duration metrics and the access log. When c.Ping is set the cluster
// is then probed once at startup so that misconfiguration or an unreachable
// cluster fails fast rather than on first use; the probe is off by default, so a
// cluster that is not up yet does not block startup.
//
// When in-process discovery applies (a service name is set and the process is
// not in mesh mode), the driver reads the discovery backend the entry's
// ${discovery} label names and turns its endpoint snapshot into
// "scheme://host:port" node addresses that override c.Addresses. This read is
// the fail-fast probe and the library's seed; runtime endpoint selection is the
// governed loadbalance chain the wrapper arms, so a retry lands on another node
// and membership changes reach the wire without a restart (see [NewClient]). In
// mesh mode the sidecar owns discovery+LB, so the static Addresses (or CloudID)
// are used unchanged. See Config.ServiceName.
//
// The entry's ${discovery} label is bound directly on the config (there is no
// family-wide fallback); the driver resolves the backend it names itself.
//
// runtime carries the container's facilities — the family's sole injection
// point; the container injects it directly, and the ctor hands it straight to
// the driver, which passes it to [NewClient]: the client is assembled complete
// in one step, with the resilience manager required: the container supplies it
// via the runtime, so a runtime without one fails at construction.
func newClient(cp context.Context, name string, c Config, d Driver,
	runtime *outbound.Runtime) (*Client, error) {
	// When in-process discovery owns the node list, a configured addresses list
	// can never take effect — say so instead of dropping it silently. (In mesh
	// mode the sidecar owns discovery, so it is the service-name that is
	// ignored; that is the documented, shared-config case and stays quiet.)
	if runtime.UsesDiscovery(c.ServiceName) && len(c.Addresses) > 0 {
		addresses := make([]string, 0, len(c.Addresses))
		for _, a := range c.Addresses {
			addresses = append(addresses, netutil.RedactURL(a))
		}
		log.Warn(cp, log.TagAppDef, "elasticsearch: addresses is ignored for an instance with a service-name: node addresses are resolved via service discovery",
			log.Strings("addresses", addresses),
			log.String("service_name", c.ServiceName))
	}
	client, err := d.CreateClient(cp, name, c, runtime)
	if err != nil {
		return nil, errutil.Explain(err, "failed to create elasticsearch client")
	}
	// The Driver returned the client complete — identity, governance and the
	// declaration transport all applied while it was built. There is no Init hook
	// and nothing else runs after this — the bean is complete when this ctor
	// returns.
	// Fail fast: probe the cluster once at startup so a misconfigured or
	// unreachable cluster surfaces during boot rather than on the first request.
	// The probe is [HealthCheck], the single liveness implementation; it goes
	// straight to the raw client on purpose — it is a connectivity check, not
	// business traffic. A failure abandons the client, so release what was just
	// applied. Off by default (c.Ping): a cluster that is not up yet must not
	// block startup.
	if c.Ping {
		pctx, cancel := context.WithTimeout(cp, c.PingTimeout)
		defer cancel()
		if err := HealthCheck(pctx, client); err != nil {
			_ = client.Close()
			return nil, errutil.Explain(err, "failed to reach elasticsearch cluster")
		}
	}
	return client, nil
}
