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

// starter.go is the inbound starter's entry point: the component declaration
// and one gs.Server per ${spring.asynq.server.<name>} entry.

// Package StarterAsynqServer registers Asynq workers: one [Server] bean per
// entry under spring.asynq.server.<name>, exported as gs.Server and built
// through a [Driver] bean. Blank-importing the package declares the
// "asynq-server" component, registers the bundled [DefaultDriver] and binds
// [Config] for every entry.
//
// The application registers its handlers with [Server.RegisterHandler] before
// the container runs the server; [Server.Run] starts the worker and blocks
// until the context is cancelled, and [Server.Stop] shuts it down, draining
// in-flight tasks for up to `shutdown-timeout`. Concurrency (`concurrency`,
// default 10) and the queue priorities (`queues`) come from [Config]; the
// Redis connection comes from the embedded common.ConnConfig keys (addr,
// username, password, db, tls). The entry's `driver` key names the [Driver]
// bean, the family-level `spring.asynq.server.default-driver` supplies its
// default, and an empty value selects the single Driver bean in the container.
// With `health` on (the default) each instance also contributes a
// health.Indicator that sends Redis's own PING.
package StarterAsynqServer

import (
	"context"

	"github.com/hibiken/asynq"
	"go-spring.org/cloud/actuator/health"
	"go-spring.org/spring/conf"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/starter"
	"go-spring.org/starter-asynq/common"
	"go-spring.org/stdlib/flatten"
)

func init() {
	// Component declares the inbound half of the asynq backend. It owns only
	// the server prefix; the outbound half is the asynq-client component.
	starter.Component("asynq-server",
		starter.Kind("asynq"),
		starter.Claims("${spring.asynq.server}", ""),
		starter.Config[Config](),
	)
	// The bundled driver is a DEFAULT bean, not a nil fallback: it is registered
	// unconditionally, so the ctor below can require one — under gs the Driver
	// is never nil. Which Driver an instance uses is the config's call: an
	// application that contributes its own names it in the entry's ${driver}
	// key; nothing is displaced implicitly.
	gs.Provide(func() Driver { return DefaultDriver{} }).Name("DefaultDriver")

	// Register one worker Server per entry under "${spring.asynq.server}".
	// The prefix names the implementation, so there is no `backend`
	// discriminator: every entry is an instance.
	gs.Module(gs.OnProperty("spring.asynq.server"), func(ctx context.Context, r gs.BeanProvider, p flatten.Storage) error {
		// `default-driver` is the one family-level key beside the entries: hidden
		// from the binder through this Storage view, it reaches the entries as
		// the `driver` tag's default.
		p = flatten.WithoutMapKeys(p, "spring.asynq.server", []string{"default-driver"})
		return conf.BindEach(p, "${spring.asynq.server}", func(name string, c Config) error {
			// The Driver param (index 2) is selected by the entry's ${driver} key:
			// unset → the single Driver bean (an error when more than one is
			// registered — then name the one to use); set → that bean name, and
			// naming a bean that does not exist fails loud.
			r.Provide(NewServer, gs.IndexArg(0, gs.ContextArg()),
				gs.IndexArg(1, gs.ValueArg(c)),
				gs.IndexArg(2, gs.TagArg(c.Driver)),
			).Name("asynq.server." + name).As[gs.Server]()

			// Health indicator sends Redis's own PING, unless disabled.
			if c.Health {
				r.Provide(func(ctx context.Context, d Driver) (*health.Indicator, error) {
					connOpt, err := d.RedisConnOpt(ctx, c)
					if err != nil {
						return nil, err
					}
					return &health.Indicator{
						Name: "asynq-server:" + name,
						Probe: func(pctx context.Context) error {
							return common.Ping(pctx, connOpt, name)
						},
					}, nil
				}, gs.IndexArg(0, gs.ContextArg()), gs.IndexArg(1, gs.TagArg(c.Driver))).Name("asynq-server:" + name)
			}
			return nil
		})
	})
}

// NewServer builds the worker Server bean. The asynq server is constructed here
// from the Driver-resolved RedisConnOpt, so there is no Init hook: the bean is
// complete when this ctor returns, and the app's handlers register against the
// lazily-created mux before Run.
func NewServer(ctx context.Context, c Config, d Driver) (*Server, error) {
	connOpt, err := d.RedisConnOpt(ctx, c)
	if err != nil {
		return nil, err
	}
	srv := asynq.NewServer(connOpt, asynq.Config{
		Concurrency:     c.Concurrency,
		Queues:          c.Queues,
		ShutdownTimeout: c.ShutdownTimeout,
		// Errors and panics inside a handler are asynq's to recover and retry;
		// a handler error is reported via ErrorHandler and a panic is recovered
		// by asynq's own guard, so we keep our own reporting out of the
		// hot path.
	})
	return &Server{srv: srv}, nil
}
