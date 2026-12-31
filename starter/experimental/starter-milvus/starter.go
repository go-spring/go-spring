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

// Package StarterMilvus connects to a Milvus vector database: one [Client]
// bean per entry under spring.milvus.<name>, named after the entry.
// Blank-importing the package declares the "milvus" component and binds
// [Config] for every entry.
//
// [Client] embeds the SDK's client.Client, so the whole SDK interface is
// promoted as-is, and every RPC is governed without opt-in at the call site:
// the resilience guard rides gRPC client interceptors installed on the dial
// options when the client is built, with the static timeout/retry baseline
// embedded in [Config] as its floor. A layer of your own goes in with
// [Client.SetCallWrapper] before the first RPC; [Client.Close] releases the
// executor and closes both connections.
//
// `addr` (required) is the gRPC endpoint, `database` (default "default") the
// default database, and `username`/`password` authenticate a cluster with auth
// on. Construction does not dial, so an unreachable backend surfaces on the
// first call; `ping` (default false) instead probes once at startup and fails
// boot. With `health` on (the default) each instance contributes a
// health.Indicator that lists collections through an unguarded connection
// ([HealthCheck]).
package StarterMilvus

import (
	"context"

	"go-spring.org/cloud/actuator/health"
	"go-spring.org/cloud/governance/dataplane/outbound"
	"go-spring.org/spring/conf"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/starter"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/flatten"
)

func init() {
	// Component declares what this starter contributes.
	starter.Component("milvus",
		starter.Kind("milvus"),
		starter.Claims("${spring.milvus}", ""),
		starter.Config[Config](),
	)

	// Register one Milvus client per entry under "${spring.milvus}". The prefix
	// names the implementation, so no `backend` discriminator is needed: every
	// entry is an instance. A gs.Module is used so each
	// instance's *Client bean can be paired with a health.Indicator registered
	// under the same name — and to attach the file:line of this registration to
	// the bean for diagnostics.
	gs.Module(gs.OnProperty("spring.milvus"), func(ctx context.Context, r gs.BeanProvider, p flatten.Storage) error {
		return conf.BindEach(p, "${spring.milvus}", func(name string, c Config) error {
			r.Provide(newClient, gs.IndexArg(0, gs.ContextArg()),
				gs.IndexArg(1, gs.ValueArg(c)),
				// The runtime is the family's sole injection point: it hands
				// out the resilience/fault/loadbalance authorities.
			).Name(name).Destroy((*Client).Close)

			// Contribute a health indicator for this instance, injecting the
			// client just registered above by name. Skipped when c.Health is
			// false.
			if c.Health {
				r.Provide(func(w *Client) *health.Indicator {
					return &health.Indicator{Name: "milvus:" + name, Probe: func(ctx context.Context) error {
						return HealthCheck(ctx, w)
					}}
				}, gs.TagArg(name)).Name("milvus:" + name)
			}
			return nil
		})
	})
}

// newClient builds the Milvus client — [NewClient] owns the whole assembly,
// guard and governance included — and when c.Ping is set probes it once so a
// wrong address or bad credential fails fast at startup instead of on first
// query; the probe is off by default, so a server that is not up yet does not
// block startup (construction is lazy and does not dial). There is no Init
// hook: the client is complete when this ctor returns.
//
// runtime carries the container's facilities — the family's sole injection
// point; the ctor hands it to [NewClient], so the client is assembled complete
// in one step, with the resilience manager required: the container supplies it
// via the runtime, so a runtime without one fails at construction.
//
// cp carries the application context gs injects into a constructor (a bare
// context.Context is not an injectable bean).
func newClient(cp context.Context, c Config, runtime *outbound.Runtime) (*Client, error) {
	ctx := cp
	w, err := NewClient(ctx, c, runtime)
	if err != nil {
		return nil, err
	}
	// Fail-fast probe: HealthCheck lists collections, verifying reachability +
	// auth. It goes through the client's retained raw connection, bypassing the
	// guard interceptors (see [HealthCheck]). On failure the client just
	// assembled is released, not leaked. Off by default (c.Ping): a server that
	// is not up yet must not block startup.
	if c.Ping {
		pctx, cancel := context.WithTimeout(ctx, c.PingTimeout)
		defer cancel()
		if err := HealthCheck(pctx, w); err != nil {
			_ = w.Close()
			return nil, errutil.Explain(err, "milvus: startup probe failed")
		}
	}
	return w, nil
}
