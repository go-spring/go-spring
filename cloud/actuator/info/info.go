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

// Package info defines the response shape of the actuator's /info endpoint:
// static build metadata of the running binary (Go toolchain, main module, VCS
// stamp, target platform, whether paths were trimmed). The collector that
// serves the endpoint encodes it and a consumer (e.g. starter-admin-ui)
// decodes it, so both sides share one shape.
package info

// Module identifies the main module the binary was built from.
type Module struct {
	Path    string `json:"path"`
	Version string `json:"version"`
}

// VCS carries the version-control stamp recorded at build time.
type VCS struct {
	Revision string `json:"vcs.revision,omitempty"`
	Time     string `json:"vcs.time,omitempty"`
	Modified string `json:"vcs.modified,omitempty"`
}

// Response is the JSON body of the /info endpoint. Pointer fields are omitted
// when the binary carries no such build setting.
type Response struct {
	Go       string  `json:"go,omitempty"`
	Module   *Module `json:"module,omitempty"`
	VCS      *VCS    `json:"vcs,omitempty"`
	OS       string  `json:"os,omitempty"`
	Arch     string  `json:"arch,omitempty"`
	TrimPath *bool   `json:"trimpath,omitempty"`
}
