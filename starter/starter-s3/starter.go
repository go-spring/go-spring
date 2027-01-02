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

// Package StarterS3 provides an S3-protocol object storage client on top of
// github.com/minio/minio-go/v7, so one config surface covers MinIO, AWS S3 and
// other S3-compatible endpoints. Blank-importing this package registers, per
// entry under the "spring.s3" prefix, a *Client bean named after the entry and,
// unless "health" is false, a health.Indicator bean named "s3:<name>" whose
// probe is [Client.Probe].
//
// [Config] is the per-entry block: "endpoint" (host:port, no scheme), the
// static credentials ("access-key-id", "secret-access-key", optional
// "session-token"), "region", "use-ssl", the shared "tls" block,
// "bucket-lookup", the "pool" block ([connpool.Settings]), "ping" /
// "ping-timeout", "health", "retry-writes" and the embedded timeout/retry
// baseline. An entry's
// "driver" key names the [Driver] bean that assembles the client; the bundled
// [DefaultDriver] is registered unconditionally, and
// "spring.s3.default-driver" is the family-level default for that key.
//
// *Client embeds the raw *minio.Client, so its whole S3 surface promotes
// unchanged. Governance and request naming ride the client's HTTP transport,
// which [NewClient] installs through a [DynamicTransport]; every promoted call
// goes through it, while [Client.Probe] routes around it on purpose.
// [Client.SetTransportWrapper] adds a layer outside that stack. Construction
// requires an *outbound.Runtime.
package StarterS3

import (
	"context"

	"github.com/minio/minio-go/v7"
	"go-spring.org/cloud/actuator/health"
	"go-spring.org/cloud/governance/dataplane/outbound"
	"go-spring.org/log"
	"go-spring.org/spring/conf"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/starter"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/flatten"
)

func init() {
	// minio-go has no per-client retry switch: MaxRetry is a package-level var
	// (10 by default) read on every request, and minio's retry loop wraps this
	// client's transport, so a governance rejection (rate limit, open circuit,
	// call timeout) would be retried inside minio up to 10 times, each attempt
	// re-entering the resilience stack. Retries belong to governance, so
	// assembly leaves one attempt. This is process-wide: it also applies to any
	// other minio client in the process; code needing another value can set
	// minio.MaxRetry after this package's init (a later init or main).
	minio.MaxRetry = 1

	// Component declares what this starter contributes.
	starter.Component("s3",
		starter.Kind("s3"),
		starter.Claims("${spring.s3}", ""),
		starter.Config[Config](),
	)
	// The bundled driver is a DEFAULT bean, not a nil fallback: it is registered
	// unconditionally, so the ctor below can require one — under gs the Driver is
	// never nil. Which Driver an instance uses is the config's call: an application
	// that contributes its own names it in the entry's ${driver} key; nothing is
	// displaced implicitly.
	gs.Provide(func() Driver { return DefaultDriver{} }).Name("DefaultDriver")

	// Register one S3 client per entry under "${spring.s3}". The prefix names
	// the implementation, so every entry is an instance and no `backend`
	// discriminator is needed. A gs.Module is used so
	// each instance's *Client bean can be paired with a health.Indicator
	// registered under the same name — and to attach the file:line of this
	// registration to the bean for diagnostics.
	gs.Module(gs.OnProperty("spring.s3"), func(ctx context.Context, r gs.BeanProvider, p flatten.Storage) error {
		// `default-driver` is the one family-level key beside the entries: hidden
		// from the binder through this Storage view, it reaches the entries as
		// the `driver` tag's default.
		p = flatten.WithoutMapKeys(p, "spring.s3", []string{"default-driver"})
		return conf.BindEach(p, "${spring.s3}", func(name string, c Config) error {
			// The wrapper bean owns the resilience executor, so the ctor builds it from
			// the injected runtime and Close tears it down. The Driver param (index 3)
			// is selected by the entry's ${driver} key: unset → the single Driver bean
			// (an error when more than one is registered — then name the one to use); set
			// → that bean name, and naming a bean that does not exist fails loud.
			r.Provide(newClient, gs.ContextArg(),
				gs.ValueArg(name),
				gs.ValueArg(c),
				gs.TagArg(c.Driver),
				// The runtime is the family's sole injection point: it hands
				// out the resilience/fault/loadbalance authorities.
			).Name(name).Destroy((*Client).Close)
			// Contribute a health indicator for this instance, injecting the
			// client just registered above by name. Skipped when c.Health is
			// false.
			if c.Health {
				r.Provide(func(w *Client) *health.Indicator {
					return &health.Indicator{Name: "s3:" + name, Probe: w.Probe}
				}, gs.TagArg(name)).Name("s3:" + name)
			}
			return nil
		})
	})
}

// newClient is the gs entry: it dispatches to the injected Driver — the required
// assembly Driver bean, which the container always supplies (the bundled
// DefaultDriver is registered unconditionally) — and the driver owns the full
// assembly. The Driver returns the Client complete: identity and governance are
// both applied while it is built, so nothing runs after this returns. See the
// Driver interface doc for the assembly contract and the two customization
// shapes. When c.Ping is set the endpoint is then probed once at startup
// (ListBuckets) so that misconfiguration or an unreachable endpoint fails fast
// rather than on first use; the probe is off by default, so an endpoint that is
// not up yet does not block startup.
//
// runtime is the runtime bean — the family's sole spokesperson: the
// resilience/fault/loadbalance authorities and the pool observer are read from
// it rather than injected one by one — the ctor hands it straight to the
// driver, which applies it in the constructor. The resilience manager is
// required — the container supplies it via the runtime — so a runtime without
// one fails at construction rather than degrading.
func newClient(cp context.Context, name string, c Config, d Driver, runtime *outbound.Runtime) (*Client, error) {
	log.Debug(cp, log.TagAppDef, "creating s3 client", func() []log.Field {
		return []log.Field{
			log.String("endpoint", c.Endpoint),
			log.String("region", c.Region),
		}
	})

	// d owns the client assembly. Governance and the pool ride the runtime
	// into the driver, so the client is assembled complete — a custom Driver's
	// client is governed too, without the Driver having to know where the
	// beans came from.
	client, err := d.CreateClient(cp, name, c, runtime)
	if err != nil {
		log.Error(cp, log.TagAppDef, err, "s3 create client failed")
		return nil, errutil.Explain(err, "failed to create s3 client")
	}
	// The Driver returned the client complete — identity and governance both
	// applied while it was built. There is no Init hook and nothing else runs
	// after this — the bean is complete when this ctor returns.
	// Fail fast: probe the endpoint once at startup so a misconfigured or
	// unreachable endpoint surfaces during boot rather than on the first
	// request. The probe is [Client.Probe], the single liveness
	// implementation — one ListBuckets straight to the connection pool, exempt
	// from rate limit, breaker and fault like every health check, so a tight
	// startup budget cannot unbalance it. A failure abandons the client, so
	// release what was just applied. Off by default (c.Ping): an endpoint that is not up yet must not
	// block startup.
	if c.Ping {
		pctx, cancel := context.WithTimeout(cp, c.PingTimeout)
		defer cancel()
		if err := client.Probe(pctx); err != nil {
			log.Error(cp, log.TagAppDef, err, "s3: startup probe failed")
			_ = client.Close()
			return nil, errutil.Explain(err, "failed to reach s3 endpoint %s", c.Endpoint)
		}
	}
	log.Info(cp, log.TagAppDef, "create s3 client success", log.String("endpoint", c.Endpoint))
	return client, nil
}
