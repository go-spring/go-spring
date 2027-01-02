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

package StarterPulsarProducer

import (
	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
	"go-spring.org/starter-pulsar/common"
)

// PublisherConfig configures one outbound instance. The embedded
// [resilience.TimeoutRetryBase] is this client's STATIC timeout/retry baseline
// for synchronous PRODUCES, seeded into the governance channel at construction.
// Its keys stay TOP-LEVEL (timeout, retry.*). There is no connect-timeout: the
// publish path has no dial site reading chain.RoundFrom.
//
// Sends are guarded no-retry by default: a send is not idempotent, so a
// governance retry.* rule sends a second message unless retry-writes is set.
type PublisherConfig struct {
	common.ConnConfig

	// Driver names this direction's [Driver] bean that assembles the instance,
	// selected by bean name. An entry that does not set it inherits the
	// implementation's family-level key `spring.pulsar.producer.default-driver` (set
	// once for every entry — the form an organization's baseline uses for "all
	// our pulsar instances share a driver"); an empty value means the single Driver
	// bean in the container — fine while the bundled [DefaultDriver] is the only
	// one, an error once a company contributes its own. Naming a bean that does
	// not exist fails construction.
	Driver string `value:"${driver:=${spring.pulsar.producer.default-driver:=}}"`

	// RetryWrites lifts the no-retry guard on publishes. Off by default: a
	// publish is not idempotent, so a governance retry sends a second message.
	// Turn it on only for publishes made idempotent by the caller, and own that
	// guarantee.
	RetryWrites bool `value:"${retry-writes:=false}"`

	resilience.TimeoutRetryBase
}
