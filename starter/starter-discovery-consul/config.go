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

package StarterDiscoveryConsul

import (
	"time"

	StarterConsul "go-spring.org/starter-consul"
)

// ConsulConfig binds the Consul agent connection under ${spring.discovery.consul}.
// The connection knobs and their `tls.*` block come from the shared
// [StarterConsul.Settings], bound FLAT: the property keys are unchanged.
type ConsulConfig struct {
	// Enabled turns this named block off without deleting it. Default true;
	// a disabled block contributes no beans (no client, no registration,
	// no discovery, no health indicator).
	Enabled bool `value:"${enabled:=true}"`

	// Settings carries address / scheme / token / datacenter / namespace /
	// tls.*, bound flat beside the capability's own keys.
	StarterConsul.Settings

	// TTL is the Consul TTL health check interval. The registry refreshes the
	// check on a heartbeat at half this interval so the instance stays passing;
	// if the process dies the check goes critical after one TTL.
	TTL time.Duration `value:"${ttl:=15s}" expr:"int($) > 0"`

	// DeregisterCriticalAfter tells Consul to drop the instance automatically if
	// its check stays critical this long (e.g. after an ungraceful crash that
	// skipped Deregister). Zero disables auto-deregistration.
	DeregisterCriticalAfter time.Duration `value:"${deregister-critical-after:=1m}"`

	// Ping enables the startup connectivity probe: when true the constructor
	// probes the cluster once and fails startup if it is unreachable, surfacing
	// misconfiguration early. Default is false: a cluster that is not up yet
	// must not block the application from starting; connectivity problems
	// surface on first use instead. Set true to restore fail-fast behaviour.
	Ping bool `value:"${ping:=false}"`

	// PingTimeout bounds the startup probe run by Ping. The 1500ms default
	// covers what ONE probe pays - dial, TLS handshake, auth and a trivial
	// request - so raise it only for a genuinely slow handshake; a server that
	// is not up yet is a reason to leave Ping off, not a longer wait.
	PingTimeout time.Duration `value:"${ping-timeout:=1500ms}" expr:"int($) > 0"`

	// Health controls whether the starter contributes a health.Indicator bean
	// for this block (readiness/startup probes via starter-actuator). On by
	// default; set false to keep it out of the aggregated health report.
	Health bool `value:"${health:=true}"`
}
