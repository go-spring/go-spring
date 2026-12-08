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

package StarterEtcd

import (
	"time"

	"go-spring.org/cloud/security"
)

// Settings is the etcd connection block shared by every etcd-backed starter.
// Embed it ANONYMOUSLY in a capability starter's config struct so the keys
// bind flat beside the capability's own (`endpoints`, `username`, ...)
// instead of nesting under an extra name.
//
// Only `endpoints` is required; every other key is optional with a safe default.
type Settings struct {
	// Endpoints lists the etcd cluster nodes to dial. The property key is
	// `endpoints` and takes one address or a comma-separated list (Go-Spring's
	// list binding), so a single node and a cluster share the same key.
	// Required: a missing or empty key fails at binding time — fail-loud, never
	// a silent localhost.
	Endpoints []string `value:"${endpoints}" expr:"len($) > 0"`

	// Username / Password authenticate against etcd when auth is enabled.
	// Leave empty for anonymous clusters.
	Username string `value:"${username:=}"`
	Password string `value:"${password:=}"`

	// DialTimeout bounds the initial connection attempt. The key keeps the
	// SDK's own name — unlike Nacos, whose SDK speaks milliseconds, clientv3
	// takes a duration natively. It is not a probe budget: a startup probe's
	// deadline comes from the caller's ctx (this block's `ping-timeout`).
	DialTimeout time.Duration `value:"${dial-timeout:=5s}"`

	// TLS configures optional transport-layer security. Off by default. Uses
	// the shared spring/cloud/security block so every starter exposes the same
	// tls.* keys.
	TLS security.TLSConfig `value:"${tls}"`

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
}
