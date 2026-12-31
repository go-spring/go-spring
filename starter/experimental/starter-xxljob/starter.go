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

// starter.go is the gs wiring: one executor per entry under
// "${spring.xxljob}". The executor is a gs.Server (its callback HTTP server),
// and it registers/removes itself with the admin on startup/shutdown.

// Package StarterXXLJob runs xxl-job handlers: one [Executor] bean per entry
// under spring.xxljob.<name>, named after the entry and exported as gs.Server.
// Blank-importing the package declares the "xxljob" component and binds
// [Config] for every entry.
//
// [Config] requires `app-name`, `admin-addresses` and `port`: the executor is
// the callback server the admin triggers, so that port must be reachable from
// it. The executor speaks the xxl-job executor protocol over plain HTTP with
// no third-party SDK. [Executor.Run] listens on `port`, registers with the
// admin and re-registers every `registry-interval`; [Executor.Stop]
// de-registers, cancels every running task and shuts the server down. The
// application registers each job with [Executor.RegisterHandler] before the
// server starts; a task runs on its own goroutine under a cancellable context
// so /kill can interrupt it. The executor never writes task logs: the
// [TaskFunc] owns <log-dir>/<logId>.log, and the executor only serves it over
// /log. With `health` on (the default) each instance contributes a
// health.Indicator reporting whether the callback server is up.
package StarterXXLJob

import (
	"context"

	"go-spring.org/cloud/actuator/health"
	"go-spring.org/spring/conf"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/starter"
	"go-spring.org/stdlib/flatten"
)

func init() {
	// Component declares what this starter contributes.
	starter.Component("xxljob",
		starter.Kind("xxljob"),
		starter.Claims("${spring.xxljob}", ""),
		starter.Config[Config](),
	)
	// Register one executor per entry under "${spring.xxljob}". The prefix
	// names the implementation, so there is no `backend` discriminator: every
	// entry is an instance.
	gs.Module(gs.OnProperty("spring.xxljob"), func(ctx context.Context, r gs.BeanProvider, p flatten.Storage) error {
		return conf.BindEach(p, "${spring.xxljob}", func(name string, c Config) error {
			r.Provide(newExecutor,
				gs.IndexArg(0, gs.ContextArg()),
				gs.IndexArg(1, gs.ValueArg(name)),
				gs.IndexArg(2, gs.ValueArg(c)),
			).Name(name).As[gs.Server]()

			// Contribute a health indicator for this instance unless the user
			// disabled it (health=false). The probe reports whether the executor's
			// callback server is still reachable by the admin.
			if c.Health {
				r.Provide(func(e *Executor) *health.Indicator {
					return e.Health()
				}, gs.TagArg(name)).Name("xxljob:" + name)
			}
			return nil
		})
	})
}
