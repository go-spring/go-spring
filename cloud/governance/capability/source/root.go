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

package source

import (
	"context"
	"sync"
	"time"

	"go-spring.org/log"
)

// Root is one control-plane root: a document of type T read from a [Source],
// pushed whole into the data plane through apply, and the [Report] that says
// which version is serving. It owns the document, not the request path — the
// authority it drives is the data-plane object the runtime holds, reached
// only through apply.
//
// Refresh is not safe for concurrent use: the source serializes deliveries,
// and the initial load happens during wiring, before the source's loop starts.
type Root[T any] struct {
	name  string
	src   Source[T]
	apply func(ctx context.Context, doc T) error

	mu     sync.RWMutex
	report Report
}

// Arm connects a root to its source: it applies the source's snapshot, then
// subscribes so every later push drives [Root.Refresh]. name is the root's
// name in reports and logs.
//
// The initial document is applied during wiring, so a document that cannot
// serve fails startup instead of arming an unconfigured root. Later pushes
// have no caller to intervene: [Root.Refresh] logs the cause and keeps the
// last good document serving.
func Arm[T any](ctx context.Context, name string, src Source[T], apply func(ctx context.Context, doc T) error) (*Root[T], error) {
	r := &Root[T]{name: name, src: src, apply: apply}
	r.report.Root = name
	if err := r.adopt(ctx, src.Snapshot()); err != nil {
		return nil, err
	}
	src.Subscribe(func(ctx context.Context, snapshot Snapshot[T]) {
		// A push has no caller; adopt records the rejection.
		_ = r.adopt(ctx, snapshot)
	})
	return r, nil
}

// Refresh pushes doc into the data plane and returns the cause when it could
// not. The caller decides what a failure means: wiring propagates it and
// refuses to start; a source push ignores it — the log is the intervention.
func (r *Root[T]) Refresh(ctx context.Context, doc T) error {
	if err := r.apply(ctx, doc); err != nil {
		log.Error(ctx, log.TagAppDef, err, r.name+": config apply failed")
		return err
	}
	log.Info(ctx, log.TagAppDef, r.name+": config applied")
	return nil
}

// adopt takes one snapshot and records the outcome in the report. A version
// equal to the one already applied is skipped (the source already dedupes
// content; this also covers the initial version arriving twice).
func (r *Root[T]) adopt(ctx context.Context, snapshot Snapshot[T]) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if snapshot.Version != "" && snapshot.Version == r.report.Applied {
		return nil
	}
	err := r.Refresh(ctx, snapshot.Value)

	r.report.Source = snapshot.Source
	r.report.Seen = snapshot.Version
	r.report.At = time.Now()
	if err != nil {
		r.report.State = StateFailed
		r.report.Error = err.Error()
		return err
	}
	r.report.Applied = snapshot.Version
	r.report.Document = snapshot.Value
	r.report.State = StateReady
	r.report.Error = ""
	return nil
}

// Status returns the root's convergence state for the actuator.
func (r *Root[T]) Status() Report {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.report
}
