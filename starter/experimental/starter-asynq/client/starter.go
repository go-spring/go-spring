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

// starter.go is the outbound starter's entry point: the component declaration
// and one producer Client bean per ${spring.asynq.client.<name>} entry.

// Package StarterAsynqClient registers Asynq producers: one [Client] bean per
// entry under spring.asynq.client.<name>, built through a [Driver] bean and
// torn down by [Client.Close]. Blank-importing the package declares the
// "asynq-client" component, registers the bundled [DefaultDriver] and binds
// [Config] for every entry.
//
// A [Client] embeds *asynq.Client, so every enqueue method is promoted, but
// only [Client.Enqueue] is governed: it runs under the outbound executor built
// at construction, with the static timeout/retry baseline embedded in [Config]
// as its floor. A call through any other promoted method bypasses rate
// limiting, breaking and retries. The Redis connection comes from the embedded
// common.ConnConfig keys (addr, username, password, db, tls). The entry's
// `driver` key names the [Driver] bean, the family-level
// `spring.asynq.client.default-driver` supplies its default, and an empty value
// selects the single Driver bean in the container. With `health` on (the
// default) each instance also contributes a health.Indicator that sends
// Redis's own PING.
package StarterAsynqClient

import (
	"context"

	"go-spring.org/cloud/actuator/health"
	"go-spring.org/cloud/governance/dataplane/outbound"
	"go-spring.org/spring/conf"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/starter"
	"go-spring.org/starter-asynq/common"
	"go-spring.org/stdlib/flatten"
)

func init() {
	// Component declares the outbound half of the asynq backend. It owns only
	// the client prefix; the inbound half is the asynq-server component.
	starter.Component("asynq-client",
		starter.Kind("asynq"),
		starter.Claims("${spring.asynq.client}", ""),
		starter.Config[Config](),
	)
	// The bundled driver is a DEFAULT bean, not a nil fallback: it is registered
	// unconditionally, so the ctor below can require one — under gs the Driver
	// is never nil. Which Driver an instance uses is the config's call: an
	// application that contributes its own names it in the entry's ${driver}
	// key; nothing is displaced implicitly.
	gs.Provide(func() Driver { return DefaultDriver{} }).Name("DefaultDriver")

	// Register one producer Client per entry under "${spring.asynq.client}".
	// The prefix names the implementation, so there is no `backend`
	// discriminator: every entry is an instance.
	gs.Module(gs.OnProperty("spring.asynq.client"), func(ctx context.Context, r gs.BeanProvider, p flatten.Storage) error {
		// `default-driver` is the one family-level key beside the entries: hidden
		// from the binder through this Storage view, it reaches the entries as
		// the `driver` tag's default.
		p = flatten.WithoutMapKeys(p, "spring.asynq.client", []string{"default-driver"})
		return conf.BindEach(p, "${spring.asynq.client}", func(name string, c Config) error {
			// The Driver param (index 2) is selected by the entry's ${driver} key:
			// unset → the single Driver bean (an error when more than one is
			// registered — then name the one to use); set → that bean name, and
			// naming a bean that does not exist fails loud.
			r.Provide(newClient, gs.IndexArg(0, gs.ContextArg()),
				gs.IndexArg(1, gs.ValueArg(c)),
				gs.IndexArg(2, gs.TagArg(c.Driver)),
				// The runtime is the family's sole injection point: it hands
				// out the resilience/fault/loadbalance authorities.
			).Name(name).Destroy((*Client).Close)

			// Health indicator sends Redis's own PING, unless disabled.
			if c.Health {
				r.Provide(func(ctx context.Context, d Driver) (*health.Indicator, error) {
					connOpt, err := d.RedisConnOpt(ctx, c)
					if err != nil {
						return nil, err
					}
					return &health.Indicator{
						Name: "asynq-client:" + name,
						Probe: func(pctx context.Context) error {
							return common.Ping(pctx, connOpt, name)
						},
					}, nil
				}, gs.IndexArg(0, gs.ContextArg()), gs.IndexArg(1, gs.TagArg(c.Driver))).Name("asynq-client:" + name)
			}
			return nil
		})
	})
}

// newClient builds the producer Client bean through the supplied Driver. The
// client is assembled complete in one step: the Driver resolves the RedisConnOpt,
// and [NewClient] fixes the identity and builds the governance executor from the
// runtime. There is no Init hook — building the Client and initializing it are
// the same act.
//
// The runtime is required: the container supplies it, and [NewClient] reads the
// resilience authority and traffic convention off it — a runtime without them
// fails at construction, never a graceful downgrade.
func newClient(ctx context.Context, c Config, d Driver, runtime *outbound.Runtime) (*Client, error) {
	connOpt, err := d.RedisConnOpt(ctx, c)
	if err != nil {
		return nil, err
	}
	return NewClient(connOpt, c.Addr, c.TimeoutRetry, runtime), nil
}
