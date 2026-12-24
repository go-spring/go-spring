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

package StarterAsynq

import (
	"github.com/hibiken/asynq"
	"go-spring.org/cloud/actuator/health"
	"go-spring.org/cloud/governance/dataplane/outbound"
	observability "go-spring.org/cloud/governance/dataplane/outbound/observe"
	"go-spring.org/log"
	"go-spring.org/spring/conf"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/starter"
	"go-spring.org/stdlib/flatten"
)

func init() {
	// Component declares what this starter contributes.
	starter.Component("asynq",
		starter.Kind("asynq"),
		starter.Claims("${spring.asynq}", ""),
		starter.Config[Config](),
	)
	// The bundled driver is a DEFAULT bean, not a nil fallback: it is registered
	// unconditionally, so the ctor below can require one — under gs the Driver
	// is never nil. Which Driver an instance uses is the config's call: an
	// application that contributes its own names it in the entry's ${driver}
	// key; nothing is displaced implicitly.
	gs.Provide(func() Driver { return DefaultDriver{} }).Name("DefaultDriver")

	// Register one Asynq instance per entry under "${spring.asynq}". The prefix
	// names the implementation, so there is no `backend` discriminator: every
	// entry is an instance. The producer Client bean is always wired; the
	// worker Server bean is additionally wired when server.enabled is true
	// (default off — a long-running worker is an opt-in, per the starter
	// conventions).
	gs.Module(gs.OnProperty("spring.asynq"), func(r gs.BeanProvider, p flatten.Storage) error {
		// `default-driver` is the one family-level key beside the entries: hidden
		// from the binder through this Storage view, it reaches the entries as
		// the `driver` tag's default. `${spring.asynq:=}`: a baseline that sets it
		// for every app must not fail the apps that have no entry at all.
		p = flatten.WithoutMapKeys(p, "spring.asynq", []string{"default-driver"})
		return conf.BindEach(p, "${spring.asynq:=}", func(name string, c Config) error {
			// The Driver param (index 2) is selected by the entry's ${driver} key:
			// unset → the single Driver bean (an error when more than one is
			// registered — then name the one to use); set → that bean name, and
			// naming a bean that does not exist fails loud.
			// Client, Server and the health indicator share the one Driver bean, so
			// every role dials through the same assembly.
			r.Provide(newClient,
				gs.IndexArg(1, gs.ValueArg(c)),
				gs.IndexArg(2, gs.TagArg(c.Driver)),
				// The runtime is the family's sole injection point: it hands
				// out the resilience/fault/loadbalance authorities.
			).Name(name).Destroy((*Client).Destroy)

			if c.Server.Enabled {
				r.Provide(NewServer,
					gs.IndexArg(1, gs.ValueArg(c)),
					gs.IndexArg(2, gs.TagArg(c.Driver)),
				).Name(name + ":server").Destroy((*Server).Destroy).
					As[gs.Server]()
			}

			// Health indicator probes Redis via a fresh inspector round trip,
			// unless the user disabled it (health=false).
			if c.Health {
				r.Provide(func(d Driver) (*health.Indicator, error) {
					connOpt, err := d.RedisConnOpt(log.RootFields(), c)
					if err != nil {
						return nil, err
					}
					return NewClientHealth(name, connOpt), nil
				}, gs.IndexArg(0, gs.TagArg(c.Driver))).Name("asynq:" + name)
			}
			return nil
		})
	})
}

// newClient builds the producer Client bean through the supplied Driver. The
// client is assembled complete in one step: the Driver resolves the RedisConnOpt,
// and [NewClient] fixes the identity and applies the params bundle it is
// handed (mgr, inj). There is no Init hook — building the Client and
// initializing it are the same act.
//
// mgr is required (blank-imported governance); a standalone, non-gs caller
// passes a fresh manager, which is exactly "governance off". The resilience
// manager is required — the container supplies it via the runtime —
// so a bundle carrying none is a construction error, never a graceful
// downgrade.
func newClient(ctx *gs.ContextProvider, c Config, d Driver, runtime *outbound.Runtime, obsFactory observability.Metrics) (*Client, error) {
	connOpt, err := d.RedisConnOpt(ctx.Context, c)
	if err != nil {
		return nil, err
	}
	return NewClient(connOpt, c.Addr, runtime.Traffic, obsFactory), nil
}

// NewServer builds the worker Server bean. The asynq server is constructed here
// from the Driver-resolved RedisConnOpt, so there is no Init hook: the bean is
// complete when this ctor returns, and the app's handlers register against the
// lazily-created mux before Run.
func NewServer(ctx *gs.ContextProvider, c Config, d Driver) (*Server, error) {
	connOpt, err := d.RedisConnOpt(ctx.Context, c)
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
