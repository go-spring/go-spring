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

package StarterLockMemory

import "time"

// Config binds one in-process lock instance under
// "spring.lock.<name>" with `backend=memory`. Besides the backend value it
// carries the startup probe and health switch (the same two keys the etcd,
// consul and redis lock starters accept; lock-k8s does not expose them), so
// switching such an instance to memory is a one-value change. Timing comes
// from the per-acquire [lock.Option] values; memory has no starter-level `ttl`
// key, unlike etcd, consul and redis.
type Config struct {
	// Backend names this instance's implementation; only backend=memory entries
	// are claimed by this starter.
	Backend string `value:"${backend}" expr:"$ == 'memory'"`

	// Health controls whether this starter contributes a health.Indicator
	// bean for this instance (readiness/startup probes via starter-actuator).
	// On by default; set false to keep it out of the aggregated health
	// report.
	Health bool `value:"${health:=true}"`

	// Ping enables the startup probe: when true the constructor takes and
	// releases one lock on the in-process locker and fails startup on error.
	// Default is false, the same as every other backend.
	Ping bool `value:"${ping:=false}"`

	// PingTimeout bounds the startup probe run by Ping.
	PingTimeout time.Duration `value:"${ping-timeout:=1500ms}" expr:"int($) > 0"`
}
