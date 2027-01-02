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
	"context"

	"go-spring.org/cloud/governance/capability/source"
	_ "go-spring.org/cloud/governance/controlplane/circuitbreaker"
	faultplane "go-spring.org/cloud/governance/controlplane/fault"
	_ "go-spring.org/cloud/governance/controlplane/ratelimit"
	_ "go-spring.org/cloud/governance/controlplane/timeoutretry"
	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
	"go-spring.org/spring/gs"
)

// This example wires one file source per control-plane root: the roots are
// isolated, so each reads its own file. The three resilience roots carry
// unprefixed keys; the fault document carries its own spring.fault.* root
// (bound through fault.Document's tags).
func init() {
	gs.Provide(func(ctx context.Context) (*source.FileSource[resilience.TimeoutRetrySettings], error) {
		return source.NewFileSource[resilience.TimeoutRetrySettings](ctx, "conf/timeoutretry.properties")
	}, gs.IndexArg(0, gs.ContextArg())).
		Name("example.timeoutretry.source").
		Destroy((*source.FileSource[resilience.TimeoutRetrySettings]).Close).
		As[source.Source[resilience.TimeoutRetrySettings]]().As[gs.Runner]()

	gs.Provide(func(ctx context.Context) (*source.FileSource[resilience.BreakerSettings], error) {
		return source.NewFileSource[resilience.BreakerSettings](ctx, "conf/breaker.properties")
	}, gs.IndexArg(0, gs.ContextArg())).
		Name("example.circuitbreaker.source").
		Destroy((*source.FileSource[resilience.BreakerSettings]).Close).
		As[source.Source[resilience.BreakerSettings]]().As[gs.Runner]()

	gs.Provide(func(ctx context.Context) (*source.FileSource[resilience.RateLimitSettings], error) {
		return source.NewFileSource[resilience.RateLimitSettings](ctx, "conf/ratelimit.properties")
	}, gs.IndexArg(0, gs.ContextArg())).
		Name("example.ratelimit.source").
		Destroy((*source.FileSource[resilience.RateLimitSettings]).Close).
		As[source.Source[resilience.RateLimitSettings]]().As[gs.Runner]()

	// Fault rules have their own root: the document lives in conf/fault.properties
	// and is pushed into the outbound fault manager, which wraps the publish
	// executor (inside the retry/breaker loop, so a fired error is counted by
	// the breaker like a real downstream failure).
	gs.Provide(func(ctx context.Context) (*source.FileSource[faultplane.Document], error) {
		return source.NewFileSource[faultplane.Document](ctx, "conf/fault.properties")
	}, gs.IndexArg(0, gs.ContextArg())).
		Name("example.fault.source").
		Destroy((*source.FileSource[faultplane.Document]).Close).
		As[source.Source[faultplane.Document]]().As[gs.Runner]()
}
