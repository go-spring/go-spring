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

// Package circuitbreaker is the CIRCUIT-BREAKER control-plane root.
//
// A break points at a service or at one interface of it, written in the rule's
// Action selector: "-" means the whole service, a real exact/prefix means one
// interface. The most specific matching rule governs a call: a real interface
// rule beats the "-" service rule, which is the FALLBACK for interfaces no
// interface rule matches. With only a service rule, every interface shares it.
// There is no global level.
//
// The document is [resilience.BreakerSettings] from the data plane — the root
// binds it, validates it at the source boundary and pushes it whole.
package circuitbreaker

import (
	"context"

	"go-spring.org/cloud/governance/capability/source"
	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
)

// Center is the circuitbreaker control-plane root: it holds this root's document and
// pushes it into the data-plane authority. See [source.Root] for the
// subscription, the initial load and the report.
type Center = source.Root[resilience.BreakerSettings]

// NewCenter arms the circuitbreaker root over the authority mgr and the source src.
func NewCenter(ctx context.Context, mgr *resilience.Manager, src source.Source[resilience.BreakerSettings]) (*Center, error) {
	return source.Arm(ctx, "circuitbreaker", src, func(_ context.Context, doc resilience.BreakerSettings) error { return mgr.ApplyBreaker(doc) })
}
