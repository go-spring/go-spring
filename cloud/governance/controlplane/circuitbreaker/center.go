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
	"sync"
	"time"

	"go-spring.org/cloud/governance/capability/source"
	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
	"go-spring.org/log"
)

// Center is the breaker control plane: it holds this root's document and pushes
// it into the outbound resilience authority.
//
// It owns the DOCUMENT, not the request path. The authority it drives is the
// same data-plane object the runtime holds; the center only calls
// [resilience.Manager.ApplyBreaker] and exposes nothing else. The request path is
// unaffected either way: an executor reads the manager's published snapshot on
// its next call.
//
// It is container-free: it knows sources only through [source.Source], so the gs
// wiring lives in starter.go.
//
// Refresh is not safe for concurrent use: the source serializes deliveries, and
// the initial load happens during wiring, before the source's loop starts.
type Center struct {
	mgr *resilience.Manager
	src source.Source[resilience.BreakerSettings]

	mu     sync.RWMutex
	report source.Report
}

// NewCenter arms the breaker root: it applies the source's snapshot, then
// subscribes so every later push drives [Center.Refresh].
//
// The initial document is applied during wiring, so a document that cannot
// serve fails startup instead of arming an unconfigured center. Later pushes
// have no caller to intervene: [Center.Refresh] logs the cause and keeps the
// last good document serving.
func NewCenter(ctx context.Context, mgr *resilience.Manager, src source.Source[resilience.BreakerSettings]) (*Center, error) {
	c := &Center{mgr: mgr, src: src}
	c.report.Root = "circuitbreaker"
	if err := c.apply(ctx, c.src.Snapshot()); err != nil {
		return nil, err
	}
	c.src.Subscribe(func(ctx context.Context, snapshot source.Snapshot[resilience.BreakerSettings]) {
		// A push has no caller; apply records the rejection.
		_ = c.apply(ctx, snapshot)
	})
	return c, nil
}

// Refresh adopts doc as this root's state and returns the cause when it could
// not, logging each rejection at its branch. The caller decides what a failure
// means: wiring propagates it and refuses to start; a source push ignores it —
// the log is the intervention.
//
// A breaker-only push moves only the breaker generation: a live rate budget or
// retry budget keeps counting.
func (c *Center) Refresh(ctx context.Context, doc resilience.BreakerSettings) error {
	if err := c.mgr.ApplyBreaker(doc); err != nil {
		log.Error(ctx, log.TagAppDef, err, "circuitbreaker: config apply failed")
		return err
	}
	log.Info(ctx, log.TagAppDef, "circuitbreaker: config applied")
	return nil
}

// apply adopts one snapshot and records the outcome in the root's report. A
// version equal to the one already applied is skipped (the source already
// dedupes content; this also covers the initial version arriving twice).
func (c *Center) apply(ctx context.Context, snapshot source.Snapshot[resilience.BreakerSettings]) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if snapshot.Version != "" && snapshot.Version == c.report.Applied {
		return nil
	}
	err := c.Refresh(ctx, snapshot.Value)

	c.report.Source = snapshot.Source
	c.report.Seen = snapshot.Version
	c.report.At = time.Now()
	if err != nil {
		c.report.State = source.StateFailed
		c.report.Error = err.Error()
		return err
	}
	c.report.Applied = snapshot.Version
	c.report.Document = snapshot.Value
	c.report.State = source.StateReady
	c.report.Error = ""
	return nil
}

// Status returns the root's convergence state for the actuator.
func (c *Center) Status() source.Report {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.report
}
