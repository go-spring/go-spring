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

// Package loadbalance is the ENDPOINT-SELECTION control-plane root: the strategy,
// its parameters, the outlier-suspension thresholds and the metadata selector.
//
// Selection is resolved per CONNECTION at wiring time, not per call, so its
// document has no Action/Match level: one rule per service.
//
// The document is [kloadbalance.Settings] from the data plane — the root binds
// it, validates it at the source boundary and pushes it whole.
package loadbalance

import (
	"context"

	"go-spring.org/cloud/governance/capability/source"
	kloadbalance "go-spring.org/cloud/governance/dataplane/outbound/loadbalance"
)

// Center is the load-balance control-plane root: it holds this root's document
// and pushes it into the endpoint-selection authority. See [source.Root] for
// the subscription, the initial load and the report.
type Center = source.Root[kloadbalance.Settings]

// NewCenter arms the load-balance root over the authority mgr and the source
// src.
func NewCenter(ctx context.Context, mgr *kloadbalance.Manager, src source.Source[kloadbalance.Settings]) (*Center, error) {
	return source.Arm(ctx, "loadbalance", src, mgr.Apply)
}
