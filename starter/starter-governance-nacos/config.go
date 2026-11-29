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
	"time"

	nacosstarter "go-spring.org/starter-nacos"
)

// governanceNacosConfig binds ${source.nacos.*}. The connection knobs come from
// the shared [nacosstarter.Settings], bound FLAT: `server`, `namespace`,
// `username` and `password` keep their keys.
type governanceNacosConfig struct {
	// Settings carries the server connection block (see [nacosstarter.Settings]).
	nacosstarter.Settings

	// DataID is the dataId holding the rules document.
	DataID string `value:"${data-id}" expr:"$ != ''"`

	// Group locates the dataId; it defaults to DEFAULT_GROUP.
	Group string `value:"${group:=DEFAULT_GROUP}"`

	// DialTimeout is this source's own knob for the SDK call timeout (default
	// 5s). It predates the shared block's `timeout-ms` key and is kept as-is;
	// [governanceNacosConfig.settings] copies it into the SDK's millisecond
	// timeout.
	DialTimeout time.Duration `value:"${dial-timeout:=5s}"`

	// Format overrides document-format detection; by default it is inferred
	// from the dataId's extension, else properties.
	Format string `value:"${format:=}"`
}

// settings returns the shared connection block with this source's own timeout
// knob folded in.
func (c governanceNacosConfig) settings() nacosstarter.Settings {
	s := c.Settings
	s.TimeoutMs = uint64(c.DialTimeout.Milliseconds())
	return s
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
