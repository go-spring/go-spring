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

// Config is one goframe WebSocket server instance's listen settings, bound
// from ${spring.goframe-ws.<name>}. Addr must be explicitly configured; the
// server does not start without it.
// Name is the goframe server name. Empty derives "goframe-ws.<entry>" at
// binding so entries are distinct by default; an explicit name is used as
// written and must be unique among the process's goframe HTTP servers, since
// goframe keeps its *ghttp.Server instances in one named registry shared with
// the http sub-package.
type Config struct {
	Addr string `value:"${addr}" expr:"$ != ''"`
	Name string `value:"${name:=}"`
}
