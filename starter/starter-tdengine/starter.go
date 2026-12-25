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

package StarterTDengine

import (
	"context"
	"net/url"

	taosws "github.com/taosdata/driver-go/v3/taosWS"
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
	// Component declares what this starter contributes.
	starter.Component("tdengine",
		starter.Kind("tdengine"),
		starter.Claims("${spring.tdengine}", ""),
		starter.Config[Config](),
	)
	// The bundled driver is a DEFAULT bean, not a nil fallback: it is registered
	// unconditionally, so the ctor below can require one — under gs the Driver is
	// never nil. Which Driver an instance uses is the config's call: an application
	// that contributes its own names it in the entry's ${driver} key; nothing is
	// displaced implicitly.
	gs.Provide(func() Driver { return DefaultDriver{} }).Name("DefaultDriver")

	// Register one TDengine client per entry under "${spring.tdengine}". The
	// prefix names the implementation, so no `backend` discriminator is needed:
	// every entry is an instance. A gs.Module (rather than gs.Group) is used so
	// each instance's *Client bean can be paired with a health.Indicator
	// registered under the same name — and to attach the file:line of this
	// registration to the bean for diagnostics.
	gs.Module(gs.OnProperty("spring.tdengine"), func(r gs.BeanProvider, p flatten.Storage) error {
		// `default-driver` is the one family-level key beside the entries: hidden
		// from the binder through this Storage view, it reaches the entries as
		// the `driver` tag's default. `${spring.tdengine:=}`: a baseline that sets it
		// for every app must not fail the apps that have no entry at all.
		p = flatten.WithoutMapKeys(p, "spring.tdengine", []string{"default-driver"})
		return conf.BindEach(p, "${spring.tdengine:=}", func(name string, c Config) error {
			// The wrapper bean owns the resilience executor, so the ctor applies it while
			// building the client (with the injected governance beans) and Destroy tears
			// it down. The Driver param (index 3) is selected by the entry's ${driver}
			// key: unset → the single Driver bean (an error when more than one is
			// registered — then name the one to use); set → that bean name, and naming a
			// bean that does not exist fails loud.
			r.Provide(newClient,
				gs.IndexArg(1, gs.ValueArg(name)),
				gs.IndexArg(2, gs.ValueArg(c)),
				gs.IndexArg(3, gs.TagArg(c.Driver)),
				// The runtime is the family's sole injection point: it hands
				// out the resilience/fault/loadbalance authorities.
			).Name(name).Destroy((*Client).Destroy)
			// Contribute a health indicator for this instance, injecting the
			// client just registered above by name. Skipped when c.Health is
			// false.
			if c.Health {
				r.Provide(func(w *Client) *health.Indicator {
					return &health.Indicator{Name: "tdengine:" + name, Probe: func(ctx context.Context) error {
						return HealthCheck(ctx, w)
					}}
				}, gs.TagArg(name)).Name("tdengine:" + name)
			}
			return nil
		})
	})
}

// newClient creates a new TDengine client based on the provided
// configuration. The driver assembles the client complete — governance applied
// while it is built — and when c.Ping is set the server is then pinged, so that
// misconfiguration or an unreachable taosAdapter fails fast rather than on
// first use; the probe is off by default, so a server that is not up yet does
// not block startup. A failed probe abandons the client.
//
// center is the runtime the container injects — the family's sole
// injection point; the ctor hands it to the driver, which passes it to
// [NewClient]. The resilience manager is required — the container supplies it
// via the runtime — so a center without one fails at construction.
func newClient(ctx *gs.ContextProvider, name string, c Config, d Driver, runtime *outbound.Runtime) (*Client, error) {
	addr := dsnAddr(c.DSN)

	log.Debug(ctx.Context, log.TagAppDef, "creating tdengine client", func() []log.Field {
		return []log.Field{log.String("dsn_addr", addr)}
	})

	// d owns client assembly (the injected Driver — the company's, or the
	// bundled default — never nil under gs) and returns the Client complete:
	// identity, governance and pool metrics are all applied while it is built.
	cl, err := d.CreateClient(ctx.Context, name, c, runtime)
	if err != nil {
		log.Error(ctx.Context, log.TagAppDef, err, "tdengine create client failed", log.String("dsn_addr", addr))
		return nil, errutil.Explain(err, "failed to create tdengine client")
	}
	if cl == nil {
		return nil, errutil.Explain(nil, "tdengine driver returned a nil client")
	}
	// Fail fast: probe the assembled client with a ping at startup. The probe is
	// [HealthCheck], the single liveness implementation; it goes straight to the
	// raw pool on purpose: it is a connectivity check, not business traffic, so
	// it must not open a span or spend limiter/breaker budget. A failure
	// abandons the client, so release what was just applied. Off by default
	// (c.Ping): a server that is not up yet must not block startup.
	if c.Ping {
		pctx, cancel := context.WithTimeout(ctx.Context, c.PingTimeout)
		defer cancel()
		if err = HealthCheck(pctx, cl); err != nil {
			log.Error(ctx.Context, log.TagAppDef, err, "tdengine: startup ping failed", log.String("dsn_addr", addr))
			_ = cl.Destroy()
			return nil, errutil.Explain(err, "failed to reach tdengine at %s", addr)
		}
	}
	log.Info(ctx.Context, log.TagAppDef, "create tdengine client success", log.String("dsn_addr", addr))
	return cl, nil
}

// HealthCheck reports whether the TDengine instance is reachable. It is a
// thin readiness probe suitable for wiring into a health endpoint, and the
// single place a TDengine liveness check is defined.
func HealthCheck(ctx context.Context, client *Client) error {
	return client.DB.PingContext(ctx)
}

// dsnAddr is the display-safe address of the DSN's first endpoint — what the
// service label, the boot log and the ping error name the instance by — read
// through the driver's own parser and normalizer, so the DSN has ONE reader:
// there is no second grammar here to drift from taosws. A DSN the driver
// rejects, or one that names no endpoint, has no address to show (the Driver
// fails on it before any address is needed); the host is taken without
// credentials, so it is safe to log. A multi-endpoint DSN is named by its
// first endpoint: one client, one label.
func dsnAddr(dsn string) string {
	cfg, err := taosws.ParseDSN(dsn)
	if err != nil || cfg.Normalize("") != nil || len(cfg.Endpoints) == 0 {
		return ""
	}
	// The normalizer builds every endpoint through net/url, so parsing one
	// back cannot fail.
	u, _ := url.Parse(cfg.Endpoints[0])
	return u.Host
}
