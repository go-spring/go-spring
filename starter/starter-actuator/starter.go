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

// Package StarterActuator exposes operational HTTP endpoints — health probes,
// build info, and runtime introspection — on a dedicated management port.
//
// The actuator is a plain gs.Server: it waits for the readiness barrier (all
// servers ready) before serving. During boot the startupProbe burns its budget
// on connection-refused retries — by design. The full working model (probe
// division of labor, mandatory startupProbe budget) lives in the starter's
// README; it is not restated here.
//
// Probe endpoints map to the three Kubernetes container probes. The z-suffixed
// paths are canonical; the older names are kept as aliases:
//
//	/healthz  (alias /health)    liveness: 200 {"status":"UP"} while serving;
//	          503 OUT_OF_SERVICE during graceful drain. Consults only
//	          indicators that declare the liveness group (usually none), so a
//	          degraded dependency never trips a liveness restart.
//	/readyz   (alias /readiness) readiness: 200 while every readiness-group
//	          indicator passes. When only non-critical indicators fail the
//	          status is DEGRADED with 200 (still serving; failures visible
//	          per-component). During graceful shutdown it flips to 503
//	          OUT_OF_SERVICE (see PreStop) so Kubernetes drains the pod before
//	          servers stop.
//	/startupz (alias /startup)   startup: the aggregate of every startup-group
//	          indicator. Backs the K8s startupProbe (see the working model
//	          above); the not-ready window itself is connection refused, not a
//	          503 from here. Unaffected by drain (startupProbe stops after
//	          first success).
//
// Introspection endpoints (all JSON unless noted):
//
//	GET  /info        build/version info from the embedded build metadata.
//
// Contributed endpoints such as /metrics register unconditionally: a
// component that contributes an endpoint means to expose it, and whether it
// exists at all is the contributor's own enable switch, not an actuator-side
// filter. Access control is the management port's business (see the Guard
// below), not per-endpoint whitelisting.
//
// The whole management port can be authenticated with
// spring.actuator.token (bearer) or spring.actuator.username /
// spring.actuator.password (HTTP Basic) via the security.Guard.
// When no scheme is configured and the listener binds non-loopback, a WARN is
// logged at startup.
//
// Health indicators are contributed by other beans: any bean exported as
// health.Indicator (a redis client wrapper, a gorm pool wrapper, ...) is
// collected here and folded into the probes with zero per-component wiring.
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

	// The actuator and every endpoint it serves hang on the same two keys.
	// spring.actuator.enabled defaults to on (the switch opts OUT), while
	// spring.actuator.addr must still be set (the address opts IN). Both must
	// hold.
	actuatorOn := gs.And(
		gs.OnProperty("spring.actuator.enabled").HavingValue("true").MatchIfMissing(),
		gs.OnProperty("spring.actuator.addr"),
	)

	// Serve the component catalog on the management port. It reads the
	// process-wide starter registry, so every starter that declares a
	// starter.Component declaration is listed with no per-component wiring.
	gs.Provide(func() *endpoint.Endpoint {
		return &endpoint.Endpoint{Pattern: "GET /components", Handler: components.NewHandler()}
	}).Name("actuator.components").Condition(actuatorOn)

	// Serve every linked control-plane root's convergence state. Each root
	// exports its center as source.Reporter; a process with no governance root
	// answers an empty list.
	gs.Provide(func(reporters []source.Reporter) *endpoint.Endpoint {
		return &endpoint.Endpoint{Pattern: "GET /governance", Handler: governance.NewHandler(reporters)}
	}, gs.TagArg("?")).Name("actuator.governance").Condition(actuatorOn)

	// The governance roots report through source.Reporter. Adapt all of them
	// once here, so a root starter does not need a second projection bean and
	// /refresh lists the same roots as /governance.
	gs.Provide(governanceRefreshReporter, gs.TagArg("?")).Name("actuator.governanceRefreshReporter").Condition(actuatorOn)

	// Serve every dynamically refreshed item's effective version — the config
	// sources and the governance roots side by side — plus the last refresh
	// round derived from them. Each starter that owns a refreshed item
	// registers its own refresh.Reporter; governance roots are adapted from
	// source.Reporter above. A process with none answers an empty list.
	gs.Provide(func(reporters []refresh.Reporter) *endpoint.Endpoint {
		return &endpoint.Endpoint{Pattern: "GET /refresh", Handler: refresh.NewHandler(reporters)}
	}, gs.TagArg("?")).Name("actuator.refresh").Condition(actuatorOn)

	// Register the actuator as a gs.Server under a distinct name so it coexists
	// with the application's main HTTP server (which also exports gs.Server).
	gs.Provide(NewServer,
		gs.IndexArg(0, gs.TagArg("${spring.actuator}")),
		gs.IndexArg(1, gs.TagArg("?")),
		gs.IndexArg(2, gs.TagArg("?")),
	).
		Name("actuator").
		Condition(actuatorOn).
		As[gs.Server]().As[gs.PreStopper]()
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
