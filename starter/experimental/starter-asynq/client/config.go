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

package StarterAsynqClient

import (
	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
	"go-spring.org/starter-asynq/common"
)

// Config defines one Asynq producer instance (enqueue) under
// spring.asynq.client.<name>.
type Config struct {
	common.ConnConfig

	// Driver names this direction's [Driver] bean that assembles the instance,
	// selected by bean name. An entry that does not set it inherits the
	// family-level `spring.asynq.client.default-driver` (set once for every
	// entry — the form an organization's baseline uses for "all our client
	// instances share a driver"); an empty value means the single Driver bean
	// in the container — fine while the bundled [DefaultDriver] is the only
	// one, an error once the application contributes its own. Naming a bean
	// that does not exist fails construction.
	Driver string `value:"${driver:=${spring.asynq.client.default-driver:=}}"`

	// Health controls whether the starter contributes a health.Indicator bean
	// for this instance (readiness/startup probes via starter-actuator). On by
	// default; set false to keep this instance out of the aggregated health
	// report, e.g. for a backend whose downtime must not pull the pod out of
	// rotation.
	Health bool `value:"${health:=true}"`

	// The embedded [resilience.TimeoutRetry] is this instance's STATIC
	// timeout/retry baseline, seeded into the governance channel at
	// construction: the policy an enqueue runs under when the pushed document
	// names no rule for this label — a pushed rule always wins, so this is the
	// "set a sensible default in config, adjust urgently through governance"
	// split. A leg left unset adopts the family's conservative floor for it,
	// field-wise (see [resilience.Conservative]) — no budget leg ever stays
	// open. Keys: timeout, connect-timeout, retry.* — the same shape
	// [discovery.Addressing] uses for its shared block.
	resilience.TimeoutRetry
}
