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

package main

import (
	"go-spring.org/cloud/governance/capability/source"
	_ "go-spring.org/cloud/governance/controlplane/admission" // puts the admission center in the container
	"go-spring.org/cloud/governance/dataplane/inbound/admission"
	"go-spring.org/spring/gs"
)

// This file wires one file source for the inbound admission root: the root is
// isolated, so it reads its own file and its keys carry no capability prefix.
// Edit conf/admission.properties while the app runs and the policy changes
// without a restart; the starter's inbound middleware picks it up through the
// admission.Manager the runtime composition root injects.
func init() {
	gs.Provide(func() (*source.FileSource[admission.Settings], error) {
		return source.NewFileSource[admission.Settings]("conf/admission.properties")
	}).
		Name("example.admission.source").
		Destroy((*source.FileSource[admission.Settings]).Close).
		Export(gs.As[source.Source[admission.Settings]](), gs.As[gs.Runner]()).
		Caller(1)
}
