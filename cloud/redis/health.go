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

package redis

import "go-spring.org/cloud/actuator/health"

// NewHealth builds a health indicator for a family client, named
// "redis:<name>". A starter registers one per configured instance and exports
// it as health.Indicator, so an application that also imports
// starter-actuator gets Redis readiness folded into /readiness with no extra
// wiring.
//
// The probe is the cheapest read-only round trip: a PING on the client's own
// probe road (see [Client.Probe]) — a pick, the shared pool, the terminal —
// so it exercises exactly what a business round physically ends on, and not
// just a bare socket. It does NOT run the governed executor: no rate limit to
// refuse a healthy instance, no breaker gate to answer with its own refusal,
// no fault rule to fail it mid-experiment, and no family metrics or access
// line to pollute — the exemption is by construction, not by layers looking
// away.
func NewHealth(name string, c *Client) *health.Indicator {
	return &health.Indicator{Name: "redis:" + name, Probe: c.Probe}
}
