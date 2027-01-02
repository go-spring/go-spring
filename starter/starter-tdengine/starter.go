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

// Package StarterTDengine provides a TDengine client on top of the
// github.com/taosdata/driver-go/v3 taosWS websocket driver, which is pure Go
// and needs no client library install. Blank-importing this package registers,
// per entry under the "spring.tdengine" prefix, a *Client bean named after the
// entry and, unless "health" is false, a health.Indicator bean named
// "tdengine:<name>".
//
// [Config] is the per-entry block: "dsn" in the driver's unified format (kept
// whole, so the driver's own query parameters pass through), the shared "tls"
// block (only tls.enabled and tls.insecure-skip-verify have a counterpart in
// the taosWS driver), the "pool" block ([connpool.Settings]) mapped onto
// database/sql, "ping" / "ping-timeout", "health" and the embedded
// timeout/retry baseline. An entry's "driver" key names the [Driver] bean that
// assembles the client; the bundled [DefaultDriver] is registered
// unconditionally, and "spring.tdengine.default-driver" is the family-level
// default for that key.
//
// *Client embeds a *sql.DB, so the whole database/sql method set promotes
// unchanged. The guard is not on the wrapper: [NewClient] installs a guarded
// connector on the pool, so every statement on every pooled connection runs
// through the governance chain, and [Client.SetCallWrapper] reorganizes that
// chain. TDengine has no transactions, so do not build on BeginTx. Construction
// requires an *outbound.Runtime.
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
	"go-spring.org/stdlib/goutil"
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
	// every entry is an instance. A gs.Module is used so
	// each instance's *Client bean can be paired with a health.Indicator
	// registered under the same name — and to attach the file:line of this
	// registration to the bean for diagnostics.
	gs.Module(gs.OnProperty("spring.tdengine"), func(ctx context.Context, r gs.BeanProvider, p flatten.Storage) error {
		// `default-driver` is the one family-level key beside the entries: hidden
		// from the binder through this Storage view, it reaches the entries as
		// the `driver` tag's default.
		p = flatten.WithoutMapKeys(p, "spring.tdengine", []string{"default-driver"})
		return conf.BindEach(p, "${spring.tdengine}", func(name string, c Config) error {
			// The wrapper bean owns the resilience executor, so the ctor applies it while
			// building the client (with the injected governance beans) and Close tears
			// it down. The Driver param (index 3) is selected by the entry's ${driver}
			// key: unset → the single Driver bean (an error when more than one is
			// registered — then name the one to use); set → that bean name, and naming a
			// bean that does not exist fails loud.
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
// runtime carries the container's facilities — the family's sole injection
// point; the ctor hands it to the driver, which passes it to [NewClient]. The
// resilience manager is required — the container supplies it via the runtime —
// so a runtime without one fails at construction.
func newClient(cp context.Context, name string, c Config, d Driver, runtime *outbound.Runtime) (*Client, error) {
	addr := dsnAddr(c.DSN)

	log.Debug(cp, log.TagAppDef, "creating tdengine client", func() []log.Field {
		return []log.Field{log.String("dsn_addr", addr)}
	})

	// d owns client assembly (the injected Driver — the company's, or the
	// bundled default — never nil under gs) and returns the Client complete:
	// identity, governance and pool metrics are all applied while it is built.
	cl, err := d.CreateClient(cp, name, c, runtime)
	if err != nil {
		log.Error(cp, log.TagAppDef, err, "tdengine create client failed", log.String("dsn_addr", addr))
		return nil, errutil.Explain(err, "failed to create tdengine client")
	}
	// Fail fast: probe the assembled client with a ping at startup. The probe is
	// [HealthCheck], the single liveness implementation; it goes straight to the
	// raw pool on purpose: it is a connectivity check, not business traffic, so
	// it must not open a span or spend limiter/breaker budget. A failure
	// abandons the client, so release what was just applied. Off by default
	// (c.Ping): a server that is not up yet must not block startup.
	if c.Ping {
		if err = HealthCheck(cp, cl); err != nil {
			log.Error(cp, log.TagAppDef, err, "tdengine: startup ping failed", log.String("dsn_addr", addr))
			_ = cl.Close()
			return nil, errutil.Explain(err, "failed to reach tdengine at %s", addr)
		}
	}
	log.Info(cp, log.TagAppDef, "create tdengine client success", log.String("dsn_addr", addr))
	return cl, nil
}

// HealthCheck reports whether the TDengine instance is reachable. It is the
// single place a TDengine liveness check is defined (the startup ping and the
// health indicator both call it) and bounds the probe on the starter's own
// wall clock by the client's ping-timeout: taosWS ignores request contexts, so
// a context deadline alone would not cut the probe off. The probe returns when
// the driver answers or when the budget expires, whichever comes first; the
// driver call underneath keeps running until its own socket timeout.
func HealthCheck(ctx context.Context, client *Client) error {
	return client.ping(ctx)
}

// ping runs database/sql's ping in the background and returns on the first of
// its answer or the timeout. The result channel is buffered so the background
// goroutine always drains even after the timeout path returns.
func (o *Client) ping(ctx context.Context) error {
	timeout := o.pingTimeout
	if timeout <= 0 {
		timeout = defaultPingTimeout
	}
	pctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	done := make(chan error, 1)
	goutil.Go(pctx, func(context.Context) { done <- o.DB.PingContext(pctx) }, goutil.InheritCancel)
	select {
	case err := <-done:
		return err
	case <-pctx.Done():
		if ctx.Err() != nil {
			return errutil.Explain(ctx.Err(), "tdengine: ping canceled")
		}
		return errutil.Explain(nil, "tdengine: ping timed out after %s", timeout)
	}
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
