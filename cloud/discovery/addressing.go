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

package discovery

// Addressing is the config block every discovery-citing client starter shares:
// the two keys that decide how an entry is addressed — the service name to
// resolve (empty means direct addressing) and the discovery backend that
// resolves it. Embed it in the starter's Config; the relative value tags
// resolve under whatever block prefix the entry binds to (the same embedding
// security.TLSConfig uses across the starter families).
//
// The tags are deliberately plain: the key carries no family prefix, so the
// block binds under whatever prefix the entry uses. Each starter resolves the
// bound name against the discovery directory the runtime carries
// (discovery.Manager.Get).
//
// Precedence — ONE rule for every client family (Redis, MySQL, MongoDB,
// http-client, ...): an entry carrying both a fixed address and a service name
// routes by the service name. service-name is an addressing choice, not a
// label — whenever it is set the entry resolves through in-process discovery
// and must cite a backend that exists (both fail loud at assembly) — and the
// configured fixed address is ignored, with a warning so a leftover is visible.
// Mesh mode reverses it: the sidecar owns discovery and load balancing, so the
// service name is ignored and the fixed address is dialed (see
// [go-spring.org/cloud/governance/dataplane/outbound.Runtime.UsesDiscovery], the one place a
// starter asks). The governance label follows the routing identity —
// <system>:<service-name> when set, else <system>:<addr> (capability/label.
// ServiceLabel) — so a rule keeps matching the entry whichever arm serves it.
//
// A ${scheme} key is deliberately NOT here: http-client has no such key and
// elasticsearch gives it a different meaning, so each family keeps its own.
type Addressing struct {
	// ServiceName routes the entry through service discovery (and load
	// balancing) instead of a fixed address. Empty means direct addressing;
	// when set, the Discovery name must identify a registered backend bean or
	// assembly fails. Mesh mode ignores it: the sidecar owns discovery+LB (see
	// [go-spring.org/cloud/governance/dataplane/outbound.Runtime.UsesDiscovery]).
	ServiceName string `value:"${service-name:=}"`

	// Discovery is the name of the discovery backend that resolves ServiceName
	// (its bean name, the configured entry's <name>, registered by a discovery starter).
	// Empty means unset: no discovery backend is wired, and the entry must not
	// route by service-name alone. There is no family-wide fallback; an entry
	// that routes by service-name names its backend here.
	Discovery string `value:"${discovery:=}"`
}
