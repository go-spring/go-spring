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

package StarterNATSProducer

import (
	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
	"go-spring.org/starter-nats/common"
)

// PublisherConfig configures one outbound instance. The embedded Governance
// block is this connection's STATIC timeout/retry baseline for PUBLISHES,
// seeded into the governance channel at construction. It is
// [resilience.TimeoutRetryBase] (timeout and retry.* only — no connect-timeout,
// because the publish path has no dial site reading chain.RoundFrom), kept
// nested under `governance` beside the top-level NATS dial options.
//
// Publishes are guarded no-retry by default: a publish is not idempotent, so a
// governance retry.* rule sends a second message unless retry-writes is set.
//
// Not unified with other producers: governance.timeout cannot abort an async
// PublishMsg once handed to nats.go (it buffers and returns).

type PublisherConfig struct {
	common.ConnConfig

	// Driver names this direction's [Driver] bean that assembles the instance,
	// selected by bean name. An entry that does not set it inherits the
	// implementation's family-level key `spring.nats.producer.default-driver` (set
	// once for every entry — the form an organization's baseline uses for "all
	// our nats instances share a driver"); an empty value means the single Driver
	// bean in the container — fine while the bundled [DefaultDriver] is the only
	// one, an error once a company contributes its own. Naming a bean that does
	// not exist fails construction.
	Driver string `value:"${driver:=${spring.nats.producer.default-driver:=}}"`

	// RetryWrites lifts the no-retry guard on publishes. Off by default: a
	// publish is not idempotent, so a governance retry sends a second message.
	// Turn it on only for publishes made idempotent by the caller, and own that
	// guarantee.
	RetryWrites bool `value:"${retry-writes:=false}"`

	Governance resilience.TimeoutRetryBase `value:"${governance}"`
}
