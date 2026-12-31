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

package StarterConsul

import (
	"time"

	"go-spring.org/cloud/security"
)

// Settings is the Consul agent connection block shared by every Consul-backed
// starter, plus the `ping` / `ping-timeout` startup-probe switch. Embed it
// ANONYMOUSLY in a capability starter's config struct so the keys bind flat
// beside the capability's own (`address`, `token`, ...) instead of nesting
// under an extra name.
//
// Only `address` is required; every other key is optional with a safe default.
// The ping / health switches are consumed by the capability constructor, not by
// [New] / [ClientParam], which ignore them.
type Settings struct {
	// Address is the Consul agent address: a `host:port` such as
	// "127.0.0.1:8500", or a full `scheme://host:port[/prefix]` — the SDK
	// splits the scheme out and a path becomes a reverse-proxy prefix.
	// Required: a missing or empty key fails at binding time — fail-loud,
	// never a silent localhost.
	Address string `value:"${address}" expr:"$ != ''"`

	// Scheme is the URI scheme for the Consul server, "http" or "https".
	// TLS.Enabled implies "https" unless a non-http scheme is named.
	Scheme string `value:"${scheme:=http}" expr:"$ in ['http', 'https']"`

	// Token is the ACL token used for requests, empty for none.
	Token string `value:"${token:=}"`

	// Datacenter is the datacenter requests target; empty uses the agent's.
	Datacenter string `value:"${datacenter:=}"`

	// Namespace is the Consul Enterprise namespace, empty for none.
	Namespace string `value:"${namespace:=}"`

	// TLS configures optional transport-layer security. Off by default. Uses
	// the shared spring/cloud/security block so every starter exposes the same
	// tls.* keys; ServerName overrides the SNI/hostname checked against the
	// server certificate when dialing by IP.
	TLS security.TLSConfig `value:"${tls}"`

	// Ping enables the startup connectivity probe: when true the constructor
	// performs one catalog read — the shared check every Consul-backed starter
	// runs — and fails startup on error, so an unreachable agent or a rejected
	// token surfaces early. It deliberately does not exercise the capability's
	// own path. Default is false: a cluster that is not up yet must not block
	// the application from starting.
	Ping bool `value:"${ping:=false}"`

	// PingTimeout bounds the startup probe run by Ping. The 1500ms default
	// covers one read, so raise it only for a genuinely slow agent; a server
	// that is not up yet is a reason to leave Ping off, not a longer wait.
	PingTimeout time.Duration `value:"${ping-timeout:=1500ms}" expr:"int($) > 0"`

	// Health controls whether the capability starter contributes a
	// health.Indicator bean for this block (readiness/startup probes via
	// starter-actuator). On by default; set false to keep it out of the
	// aggregated health report.
	Health bool `value:"${health:=true}"`
}
