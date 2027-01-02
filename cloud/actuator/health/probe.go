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

package health

// StatusOutOfService is the probe response status during graceful drain: every
// probe endpoint answers 503 with this status while the instance is going away.
// It is a probe-endpoint state, not a component verdict.
const StatusOutOfService Status = "OUT_OF_SERVICE"

// ComponentStatus is one indicator's result as reported under a probe endpoint.
type ComponentStatus struct {
	Status Status `json:"status"`
	Error  string `json:"error,omitempty"`
}

// ProbeResponse is the JSON body of the probe endpoints (/healthz, /readyz,
// /startupz): the aggregate status and, when any indicator contributed, the
// per-component detail keyed by indicator name. A collector encodes it and a
// consumer (e.g. starter-admin-ui) decodes it, so both sides share one shape.
type ProbeResponse struct {
	Status     Status                     `json:"status"`
	Components map[string]ComponentStatus `json:"components,omitempty"`
}
