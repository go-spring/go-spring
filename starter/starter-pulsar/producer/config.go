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
// [resilience.TimeoutRetry] is this client's STATIC timeout/retry baseline for
// synchronous PRODUCES, seeded into the governance channel at construction. Its
// keys stay TOP-LEVEL (timeout, connect-timeout, retry.*), as they always have
// been for this backend.
//
// Retry stays zero (exactly once) by default ON PURPOSE: a send is not
// idempotent, so a retry here is a second message.
type PublisherConfig struct {
	common.ConnConfig

	resilience.TimeoutRetry
}
