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

package StarterActuator

import (
	"go-spring.org/cloud/actuator/components"
	"go-spring.org/cloud/actuator/endpoint"
	"go-spring.org/cloud/actuator/governance"
	"go-spring.org/cloud/actuator/refresh"
	"go-spring.org/cloud/governance/capability/source"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/starter"
)

func init() {
	// Component declares what this starter contributes.
	starter.Component("actuator",
		starter.Kind("actuator"),
		starter.Claims("${spring.actuator}", ""),
		starter.Config[Config](),
	)
	// Serve the component catalog on the management port. It reads the
	// process-wide starter registry, so every starter that declares a
	// starter.Component declaration is listed with no per-component wiring.
	gs.Provide(func() *endpoint.Endpoint {
		return &endpoint.Endpoint{Pattern: "GET /components", Handler: components.NewHandler()}
	}).Name("actuator.components").Condition(gs.And(
		gs.OnProperty("spring.actuator.enabled").HavingValue("true").MatchIfMissing(),
		gs.OnProperty("spring.actuator.addr"),
	))

	// Serve every linked control-plane root's convergence state. Each root
	// exports its center as source.Reporter; a process with no governance root
	// answers an empty list.
	gs.Provide(func(reporters []source.Reporter) *endpoint.Endpoint {
		return &endpoint.Endpoint{Pattern: "GET /governance", Handler: governance.NewHandler(reporters)}
	}, gs.TagArg("?")).Name("actuator.governance").Condition(gs.And(
		gs.OnProperty("spring.actuator.enabled").HavingValue("true").MatchIfMissing(),
		gs.OnProperty("spring.actuator.addr"),
	))

	// The governance roots report through source.Reporter. Adapt all of them
	// once here, so a root starter does not need a second projection bean and
	// /refresh lists the same roots as /governance.
	gs.Provide(governanceRefreshReporter, gs.TagArg("?")).Name("actuator.governanceRefreshReporter").Condition(gs.And(
		gs.OnProperty("spring.actuator.enabled").HavingValue("true").MatchIfMissing(),
		gs.OnProperty("spring.actuator.addr"),
	))

	// Serve every dynamically refreshed item's effective version — the config
	// sources and the governance roots side by side — plus the last refresh
	// round derived from them. Each starter that owns a refreshed item
	// registers its own refresh.Reporter; governance roots are adapted from
	// source.Reporter above. A process with none answers an empty list.
	gs.Provide(func(reporters []refresh.Reporter) *endpoint.Endpoint {
		return &endpoint.Endpoint{Pattern: "GET /refresh", Handler: refresh.NewHandler(reporters)}
	}, gs.TagArg("?")).Name("actuator.refresh").Condition(gs.And(
		gs.OnProperty("spring.actuator.enabled").HavingValue("true").MatchIfMissing(),
		gs.OnProperty("spring.actuator.addr"),
	))

	// Register the actuator as a gs.Server under a distinct name so it coexists
	// with the application's main HTTP server (which also exports gs.Server).
	// The starter convention: spring.actuator.enabled defaults to on (the
	// switch opts OUT), while spring.actuator.addr must still be set — the
	// address opts IN. Both must hold.
	gs.Provide(NewServer,
		gs.IndexArg(0, gs.TagArg("${spring.actuator}")),
		gs.IndexArg(1, gs.TagArg("?")),
		gs.IndexArg(2, gs.TagArg("?")),
	).
		Name("actuator").
		Condition(gs.And(
			gs.OnProperty("spring.actuator.enabled").HavingValue("true").MatchIfMissing(),
			gs.OnProperty("spring.actuator.addr"),
		)).
		As[gs.Server]()
}

// governanceRefreshReporter projects every control-plane root's source report
// into the actuator's refresh contract. The source report keeps the fields
// /governance exposes (Seen, Document); /refresh carries the effective version
// and its last-apply outcome.
func governanceRefreshReporter(reporters []source.Reporter) refresh.Reporter {
	return refresh.ReporterFunc(func() []refresh.Report {
		reports := make([]refresh.Report, 0, len(reporters))
		for _, rep := range reporters {
			r := rep.Status()
			reports = append(reports, refresh.Report{
				Item:    r.Root,
				Source:  r.Source,
				Version: r.Applied,
				State:   refresh.State(r.State),
				Error:   r.Error,
				At:      r.At,
			})
		}
		return reports
	})
}
