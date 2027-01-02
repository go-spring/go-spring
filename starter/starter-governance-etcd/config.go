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

package StarterGovernanceEtcd

import (
	"time"

	StarterEtcd "go-spring.org/starter-etcd"
)

// locators is the fixed root→key table. It is a struct, not a map, so the
// allowed root names are statically readable by gs-schema; an empty value means
// that root's document is not configured and its default source stays armed.
type locators struct {
	// Loadbalance is the key holding the selection document (loadbalance.Settings).
	Loadbalance string `value:"${loadbalance:=}"`

	// TimeoutRetry is the key holding the timeout/retry document
	// (resilience.TimeoutRetrySettings).
	TimeoutRetry string `value:"${timeoutretry:=}"`

	// RateLimit is the key holding the rate-limit document
	// (resilience.RateLimitSettings).
	RateLimit string `value:"${ratelimit:=}"`

	// CircuitBreaker is the key holding the circuit-breaker document
	// (resilience.BreakerSettings).
	CircuitBreaker string `value:"${circuitbreaker:=}"`

	// Admission is the key holding the inbound admission document
	// (admission.Settings).
	Admission string `value:"${admission:=}"`

	// Fault is the key holding the fault-injection document (fault.Document).
	Fault string `value:"${fault:=}"`
}

// transportConfig binds ${spring.governance.source}: etcd's connection block
// and one document address per root. There is ONE transport per process — but
// not necessarily one document. The backend key is arbitrated by the module
// before binding.
type transportConfig struct {
	// AppName is the application identity used to derive a root's document
	// location when that root has no explicit entry: /<app-name>/governance/
	// <root>.yaml. It is required only when at least one root is defaulted; an
	// explicit `key.<root>` entry always wins.
	AppName string `value:"${app-name:=}"`

	// Settings carries endpoints / username / password / dial-timeout / tls.*,
	// bound flat beside the source's own keys.
	StarterEtcd.Settings

	// Ping enables the startup connectivity probe: when true the constructor
	// performs one Status against the first endpoint — the shared check every
	// etcd-backed starter runs — and fails startup on error, so an unreachable
	// cluster or rejected credentials surface early. It deliberately does not
	// exercise the capability's own path. Default is false: a cluster that is
	// not up yet must not block the application from starting.
	Ping bool `value:"${ping:=false}"`

	// PingTimeout bounds the startup probe run by Ping. The 1500ms default
	// covers one Status call, so raise it only for a genuinely slow cluster; a
	// cluster that is not up yet is a reason to leave Ping off, not a longer
	// wait.
	PingTimeout time.Duration `value:"${ping-timeout:=1500ms}" expr:"int($) > 0"`

	// Health controls whether the capability starter contributes a
	// health.Indicator bean for this block (readiness/startup probes via
	// starter-actuator). On by default; set false to keep it out of the
	// aggregated health report.
	Health bool `value:"${health:=true}"`

	// Format overrides document-format detection for every root; by default it
	// is inferred from each key's extension, else properties.
	Format string `value:"${format:=}"`

	// Key addresses each root's document. The table name states what the
	// values are, so a different backend contributes its own table.
	Key locators `value:"${key:=}"`
}

// defaultKey derives a root's document key from the application identity. Only
// a root without an explicit `key.<root>` entry reaches this path; a missing
// document at the derived key leaves the root unconfigured instead of failing
// startup.
func defaultKey(app, root string) string {
	return "/" + app + "/governance/" + root + ".yaml"
}
