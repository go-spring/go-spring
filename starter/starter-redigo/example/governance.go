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
	"go-spring.org/cloud/governance/controlplane/ratelimit"
	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
	"go-spring.org/spring/gs"
)

// This file wires one file source for the rate-limit root: the root is
// isolated, so it reads its own file and its keys carry no capability prefix.
// Edit conf/ratelimit.properties while the app runs and the policy changes
// without a restart. Importing the control-plane root puts the center in the
// container; the runtime composition root injects it.
var _ = ratelimit.Center{}

func init() {
	gs.Provide(func() (*source.FileSource[resilience.RateLimitSettings], error) {
		return source.NewFileSource[resilience.RateLimitSettings]("conf/ratelimit.properties")
	}).
		Name("example.ratelimit.source").
		Destroy((*source.FileSource[resilience.RateLimitSettings]).Close).
		Export(gs.As[source.Source[resilience.RateLimitSettings]](), gs.As[gs.Runner]()).
		Caller(1)
}
