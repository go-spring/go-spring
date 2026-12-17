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

package StarterGoFrameWS

// Config is one goframe WebSocket server instance's listen settings, bound from
// ${spring.goframe-ws.<name>}. The fields mirror the http sibling because the
// *ghttp.Server owns the listener. Addr must be explicitly configured; the
// server does not start without it.
// Name must be unique among the goframe HTTP servers in the process: goframe
// keeps its *ghttp.Server instances in a named registry, so two instances
// sharing a name are the same server.
type Config struct {
	// Driver names the [Driver] bean that assembles this instance, selected by
	// bean name. An entry that does not set it inherits the family-level key
	// `spring.goframe-ws.default-driver` (set once for every entry); an empty value
	// means the single Driver bean in the container — fine while the bundled
	// [DefaultDriver] is the only one, an error once the application contributes
	// its own. Naming a bean that does not exist fails construction.
	Driver string `value:"${driver:=${spring.goframe-ws.default-driver:=}}"`

	Addr string `value:"${addr}" expr:"$ != ''"`
	Name string `value:"${name:=goframe}"`
}
