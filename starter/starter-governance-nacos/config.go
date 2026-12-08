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

package StarterGovernanceNacos

import (
	"strings"

	StarterNacos "go-spring.org/starter-nacos"
)

// locators is the fixed root→dataId table. It is a struct, not a map, so the
// allowed root names are statically readable by gs-schema; an empty value
// means that root's document is not configured and its default source stays
// armed.
type locators struct {
	// Loadbalance is the dataId holding the selection document
	// (loadbalance.Settings).
	Loadbalance string `value:"${loadbalance:=}"`

	// TimeoutRetry is the dataId holding the timeout/retry document
	// (resilience.TimeoutRetrySettings).
	TimeoutRetry string `value:"${timeoutretry:=}"`

	// RateLimit is the dataId holding the rate-limit document
	// (resilience.RateLimitSettings).
	RateLimit string `value:"${ratelimit:=}"`

	// CircuitBreaker is the dataId holding the circuit-breaker document
	// (resilience.BreakerSettings).
	CircuitBreaker string `value:"${circuitbreaker:=}"`

	// Admission is the dataId holding the inbound admission document
	// (admission.Settings).
	Admission string `value:"${admission:=}"`

	// Fault is the dataId holding the fault-injection document
	// (fault.Document).
	Fault string `value:"${fault:=}"`
}

// transportConfig binds ${spring.governance.source}: which backend serves the
// governance documents, Nacos's connection block, and one document address per
// root. There is ONE transport per process — but not necessarily one document.
type transportConfig struct {
	// Backend is the arbiter: more than one source starter may be imported, and
	// only the named one binds (and therefore validates) the rest of the block.
	Backend string `value:"${backend}" expr:"$ != ''"`

	// AppName is the application identity used to derive a root's document
	// dataId when that root has no explicit entry:
	// <app-name>-governance-<root>.yaml. It is required only when at least one
	// root is defaulted; an explicit `data-id.<root>` entry always wins.
	AppName string `value:"${app-name:=}"`

	// Settings carries the server connection block (see [StarterNacos.Settings]),
	// bound FLAT: `server`, `namespace`, `username` and `password` keep their
	// keys.
	StarterNacos.Settings

	// Group locates every document; it defaults to DEFAULT_GROUP and is shared
	// by all roots (the dataId is what differs per root).
	Group string `value:"${group:=DEFAULT_GROUP}"`

	// Format overrides document-format detection for every root; by default it
	// is inferred from each dataId's extension, else properties.
	Format string `value:"${format:=}"`

	// DataID addresses each root's document. The table name states what the
	// values are, so a different backend contributes its own table.
	DataID locators `value:"${data-id:=}"`
}

// defaultDataID derives a root's document dataId from the application identity.
// Only a root without an explicit `data-id.<root>` entry reaches this path; an
// absent document at the derived dataId leaves the root unconfigured instead of
// failing startup.
func defaultDataID(app, root string) string {
	return app + "-governance-" + root + ".yaml"
}

// sourceFormat resolves one rule document's format: an explicit format wins,
// else the dataId's extension, else properties.
func sourceFormat(explicit, dataID string) string {
	if explicit != "" {
		return explicit
	}
	if i := strings.LastIndexByte(dataID, '.'); i >= 0 {
		if ext := dataID[i+1:]; ext != "" {
			return ext
		}
	}
	return "properties"
}
