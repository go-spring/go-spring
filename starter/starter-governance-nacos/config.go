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

// governanceNacosConfig binds ${source.nacos.*}. The connection knobs come from
// the shared [StarterNacos.Settings], bound FLAT: `server`, `namespace`,
// `username` and `password` keep their keys.
type governanceNacosConfig struct {
	// Settings carries the server connection block (see [StarterNacos.Settings]).
	StarterNacos.Settings

	// DataID is the dataId holding the rules document.
	DataID string `value:"${data-id}" expr:"$ != ''"`

	// Group locates the dataId; it defaults to DEFAULT_GROUP.
	Group string `value:"${group:=DEFAULT_GROUP}"`

	// Format overrides document-format detection; by default it is inferred
	// from the dataId's extension, else properties.
	Format string `value:"${format:=}"`
}

// sourceFormat resolves the rule document format: an explicit format wins, else
// the name's extension, else properties.
func sourceFormat(explicit, name string) string {
	if explicit != "" {
		return explicit
	}
	if i := strings.LastIndexByte(name, '.'); i >= 0 {
		if ext := name[i+1:]; ext != "" {
			return ext
		}
	}
	return "properties"
}
