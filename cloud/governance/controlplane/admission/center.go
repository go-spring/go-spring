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

// Package admission is the INBOUND-ADMISSION control-plane root: rate limit,
// concurrency cap and handling budget for the entrances this process serves.
//
// It is the server-side counterpart of the outbound roots: one document, one
// source, one last-good, keyed by the entrance label a server adapter passes.
// The document is [admission.Settings] from the data plane — the root binds it
// (conf.Bind validates at the source boundary) and pushes it whole.
package admission

import (
	"context"

	"go-spring.org/cloud/governance/capability/source"
	"go-spring.org/cloud/governance/dataplane/inbound/admission"
)

// Center is the admission control-plane root: it holds this root's document and
// pushes it into the data-plane authority. See [source.Root] for the
// subscription, the initial load and the report.
type Center = source.Root[admission.Settings]

// NewCenter arms the admission root over the authority mgr and the source src.
func NewCenter(ctx context.Context, mgr *admission.Manager, src source.Source[admission.Settings]) (*Center, error) {
	return source.Arm(ctx, "admission", src, func(_ context.Context, doc admission.Settings) error { return mgr.Apply(doc) })
}
