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

// Package timeoutretry is the TIMEOUT + RETRY control-plane root: the call
// deadline, the retry schedule and the label-scoped retry budget.
//
// The scope is written in the rule's Action selector: "-" means the whole
// service, a real exact/prefix means one interface. A real interface rule always
// wins over the service marker. There is no global level: a label with no
// matching rule runs unbounded.
//
// The document is [resilience.TimeoutRetrySettings] from the data plane — the root
// binds it, validates it at the source boundary and pushes it whole.
package timeoutretry

import (
	"context"

	"go-spring.org/cloud/governance/capability/source"
	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
)

// Center is the timeoutretry control-plane root: it holds this root's document and
// pushes it into the data-plane authority. See [source.Root] for the
// subscription, the initial load and the report.
type Center = source.Root[resilience.TimeoutRetrySettings]

// NewCenter arms the timeoutretry root over the authority mgr and the source src.
func NewCenter(ctx context.Context, mgr *resilience.Manager, src source.Source[resilience.TimeoutRetrySettings]) (*Center, error) {
	return source.Arm(ctx, "timeoutretry", src, func(_ context.Context, doc resilience.TimeoutRetrySettings) error { return mgr.ApplyTimeoutRetry(doc) })
}
