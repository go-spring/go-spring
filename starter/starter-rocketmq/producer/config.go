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

package StarterRocketMQProducer

import (
	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
	"go-spring.org/starter-rocketmq/common"
)

// PublisherConfig configures one outbound instance. The embedded
// [resilience.TimeoutRetry] is this instance's STATIC timeout/retry baseline,
// seeded into the governance channel at construction: the policy a publish runs
// under when the pushed document names no rule for this label.
//
// Retry stays zero (exactly once) by default ON PURPOSE: publishing is not
// idempotent, so a retry here is a second message. A document that wants one
// must declare it explicitly; the SDK's own `retry` is the other place, and
// the two multiply when both are non-zero — pick one.
type PublisherConfig struct {
	common.ConnConfig

	// Driver names this direction's [Driver] bean that assembles the instance,
	// selected by bean name. An entry that does not set it inherits the
	// implementation's family-level key `spring.rocketmq.producer.default-driver` (set
	// once for every entry — the form an organization's baseline uses for "all
	// our rocketmq instances share a driver"); an empty value means the single Driver
	// bean in the container — fine while the bundled [DefaultDriver] is the only
	// one, an error once a company contributes its own. Naming a bean that does
	// not exist fails construction.
	Driver string `value:"${driver:=${spring.rocketmq.producer.default-driver:=}}"`

	resilience.TimeoutRetry
}
