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

import "go-spring.org/cloud/actuator/health"

// newHealth builds this instance's health indicator: a bounded NameServer
// reachability check through the publisher's public Ping. The name is prefixed
// by the direction so two instances — or both directions in one process — never
// collide. Groups is left empty on purpose: the collector's family-wide default
// routes it to readiness + startup, never liveness (a broker outage must not
// restart the pod), exactly like the other client starters.
func newHealth(name string, p *Publisher) *health.Indicator {
	return &health.Indicator{
		Name:  "rocketmq-producer:" + name,
		Probe: p.Ping,
	}
}
