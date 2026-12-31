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

package at

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"

	"go-spring.org/cloud/experimental/transaction"
	"go-spring.org/cloud/governance/capability/matcher"
	"go-spring.org/cloud/governance/capability/ratelimit"
	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
	"go-spring.org/log"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/randutil"
)

// ErrUnknownTransaction is returned when a branch registers under, or a caller
// resolves, an XID the coordinator does not know (never begun, or already
// resolved).
var ErrUnknownTransaction = errors.New("at: unknown global transaction")

// AtCoordinator is the bundled in-process [Coordinator]. It is a concrete type
// with open fields — set what an instance needs after [NewCoordinator] and
// export it as [Coordinator] at bean registration. With no Lock it provides no
// write-write isolation, which is acceptable for single-writer setups and
// tests; pass one in production.
type AtCoordinator struct {
	// Lock is the [GlobalLock] a resource interceptor reaches through
	// [Coordinator.GlobalLock] and the coordinator releases when a global
	// transaction resolves.
	Lock GlobalLock

	// Retry is applied to each branch's second-phase operation. The zero value
	// means a single attempt; a non-zero policy is useful because
	// commit/rollback are expected to eventually succeed. A non-zero policy
	// applies to every error a phase returns: setting Retry is the caller's
	// statement that the phase may be repeated. An error that must not be repeated
	// opts out by implementing Retryable() with false.
	Retry Retry

	// Store is the transaction-log [transaction.Store]. When set, the
	// coordinator persists each global transaction's branches and phase-two
	// decision under [transaction.ModeAT], so [Coordinator.Recover] can resolve
	// an in-doubt transaction after a crash. The resource-side undo logs remain
	// the durable record of what to restore; this log records which branches
	// participated and whether commit or rollback was decided.
	Store transaction.Store

	// Metrics receives the terminal-outcome counter (model "at"), the same
	// seam Saga and TCC use. A nil MetricsObserver disables the metric.
	Metrics transaction.MetricsObserver

	mu       sync.Mutex
	active   map[string][]Branch // xid -> registered branches, in registration order
	enrolled map[string]Branch   // branch id -> startup-enrolled branch
}

var _ Coordinator = (*AtCoordinator)(nil)

// NewCoordinator returns an [AtCoordinator]. With no Lock it provides no
// write-write isolation, which is a valid transparent setup for tests and
// single-writer development.
func NewCoordinator() *AtCoordinator {
	return &AtCoordinator{
		active:   make(map[string][]Branch),
		enrolled: make(map[string]Branch),
	}
}

func (c *AtCoordinator) Begin(ctx context.Context) (context.Context, string) {
	xid := randutil.Hex(16) // a random 16-byte hex global transaction id
	c.mu.Lock()
	c.active[xid] = nil
	c.mu.Unlock()
	c.persist(ctx, xid, StatusBegun)
	return WithXID(ctx, xid), xid
}

func (c *AtCoordinator) Enroll(b Branch) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.enrolled[b.ID()] = b
}

func (c *AtCoordinator) Enrolled() []Branch {
	c.mu.Lock()
	defer c.mu.Unlock()
	ids := make([]string, 0, len(c.enrolled))
	for id := range c.enrolled {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	branches := make([]Branch, len(ids))
	for i, id := range ids {
		branches[i] = c.enrolled[id]
	}
	return branches
}

func (c *AtCoordinator) GlobalLock() GlobalLock { return c.Lock }

// enrolledByID resolves a log's branch ids against the enrolled resources,
// returning the found branches in log order and the ids no resource enrolled.
func (c *AtCoordinator) enrolledByID(ids []string) ([]Branch, []string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	branches := make([]Branch, 0, len(ids))
	var missing []string
	for _, id := range ids {
		if b, ok := c.enrolled[id]; ok {
			branches = append(branches, b)
		} else {
			missing = append(missing, id)
		}
	}
	return branches, missing
}

func (c *AtCoordinator) Register(ctx context.Context, xid string, b Branch) error {
	c.mu.Lock()
	branches, ok := c.active[xid]
	if !ok {
		c.mu.Unlock()
		return errutil.Explain(ErrUnknownTransaction, "xid %q", xid)
	}
	// Deduplicate by resource id: a database that writes several times in one
	// global transaction is committed/rolled back exactly once.
	if slices.ContainsFunc(branches, func(x Branch) bool { return x.ID() == b.ID() }) {
		c.mu.Unlock()
		return nil
	}
	c.active[xid] = append(branches, b)
	c.mu.Unlock()
	c.persist(ctx, xid, StatusBegun)
	return nil
}

func (c *AtCoordinator) Commit(ctx context.Context, xid string) error {
	branches, err := c.take(xid)
	if err != nil {
		return err
	}
	defer c.release(ctx, xid)

	// Persist the decision before phase two: a crash after this point must
	// re-run the commit, never infer rollback.
	c.persistBranches(ctx, xid, StatusCommitting, branches)

	var errs []error
	for _, b := range branches {
		if e := c.runPhase(ctx, xid, b, PhaseCommit, b.Commit); e != nil {
			errs = append(errs, errutil.Explain(e, "branch %q commit", b.ID()))
		}
	}
	if len(errs) > 0 {
		c.persistBranches(ctx, xid, StatusCommitFailed, branches)
		c.finish(ctx, xid, StatusCommitFailed, branches)
	} else {
		c.persistBranches(ctx, xid, StatusCommitted, branches)
		c.finish(ctx, xid, StatusCommitted, branches)
	}
	return errors.Join(errs...)
}

func (c *AtCoordinator) Rollback(ctx context.Context, xid string) error {
	branches, err := c.take(xid)
	if err != nil {
		return err
	}
	defer c.release(ctx, xid)

	// Persist the decision before phase two: a crash after this point must
	// re-run the rollback, never infer commit.
	c.persistBranches(ctx, xid, StatusRollingBack, branches)

	// Undo in reverse registration order, mirroring the reverse-order compensation
	// of Saga/TCC: later branches are unwound before earlier ones.
	var errs []error
	for _, b := range slices.Backward(branches) {
		if e := c.runPhase(ctx, xid, b, PhaseRollback, b.Rollback); e != nil {
			errs = append(errs, errutil.Explain(e, "branch %q rollback", b.ID()))
		}
	}
	if len(errs) > 0 {
		c.persistBranches(ctx, xid, StatusRollbackFailed, branches)
		c.finish(ctx, xid, StatusRollbackFailed, branches)
	} else {
		c.persistBranches(ctx, xid, StatusRolledBack, branches)
		c.finish(ctx, xid, StatusRolledBack, branches)
	}
	return errors.Join(errs...)
}

// Recover resolves the transactions a crash left non-terminal. It scans the
// store for AT logs and drives each to its recorded outcome:
//
//   - StatusBegun (no decision): roll back — Seata's undecided rule;
//   - StatusCommitting / StatusCommitFailed: re-run the commit;
//   - StatusRollingBack / StatusRollbackFailed: re-run the rollback.
//
// Branches are looked up by id among the enrolled resources; a branch the log
// names but no resource enrolled is reported and skipped (its undo logs remain
// for the resource-side scan). Every phase is idempotent, so re-running one is
// safe. With no Store, Recover is a no-op and reports LogRead so the
// resource-side scan runs.
//
// The returned [RecoverResult] carries every commit-decided xid even when its
// commit replay failed, so a resource-side scan never rolls back a committed
// transaction's residual undo logs. When the store cannot be listed, LogRead is
// false and the caller must not scan.
func (c *AtCoordinator) Recover(ctx context.Context) (RecoverResult, error) {
	if c.Store == nil {
		return RecoverResult{LogRead: true}, nil
	}
	logs, err := c.Store.List(ctx, transaction.ModeAT)
	if err != nil {
		return RecoverResult{}, errutil.Explain(err, "at recovery: list transaction logs failed")
	}

	res := RecoverResult{LogRead: true}
	var errs []error
	for _, entry := range logs {
		status := Status(entry.Status)
		if status.IsTerminal() {
			continue
		}
		if status == StatusCommitting || status == StatusCommitFailed {
			res.CommitDecided = append(res.CommitDecided, entry.ID)
		}
		branches, missing := c.enrolledByID(entry.Done)
		if len(missing) > 0 {
			log.Warn(ctx, log.TagAppDef, "at recovery: branch not enrolled, skipping",
				log.String("xid", entry.ID), log.Any("branches", missing))
		}
		if e := c.recoverOne(ctx, entry.ID, status, branches); e != nil {
			errs = append(errs, errutil.Explain(e, "at recovery: xid %q", entry.ID))
		}
	}
	return res, errors.Join(errs...)
}

func (c *AtCoordinator) recoverOne(ctx context.Context, xid string, status Status, branches []Branch) error {
	var errs []error
	switch status {
	case StatusCommitting, StatusCommitFailed:
		for _, b := range branches {
			if e := c.runPhase(ctx, xid, b, PhaseCommit, b.Commit); e != nil {
				errs = append(errs, errutil.Explain(e, "branch %q commit", b.ID()))
			}
		}
		if len(errs) > 0 {
			c.persistBranches(ctx, xid, StatusCommitFailed, branches)
			c.finish(ctx, xid, StatusCommitFailed, branches)
		} else {
			c.persistBranches(ctx, xid, StatusCommitted, branches)
			c.finish(ctx, xid, StatusCommitted, branches)
		}
	default: // StatusBegun, StatusRollingBack, StatusRollbackFailed
		for _, b := range slices.Backward(branches) {
			if e := c.runPhase(ctx, xid, b, PhaseRollback, b.Rollback); e != nil {
				errs = append(errs, errutil.Explain(e, "branch %q rollback", b.ID()))
			}
		}
		if len(errs) > 0 {
			c.persistBranches(ctx, xid, StatusRollbackFailed, branches)
			c.finish(ctx, xid, StatusRollbackFailed, branches)
		} else {
			c.persistBranches(ctx, xid, StatusRolledBack, branches)
			c.finish(ctx, xid, StatusRolledBack, branches)
		}
	}
	c.release(ctx, xid)
	return errors.Join(errs...)
}

// finish records the transaction's resolved outcome: the outcome counter and a
// log line. A succeeded phase two (committed or rolled back) is Info; a failed
// one is Warn — a rollback failure may leave the system inconsistent and needs
// alerting.
func (c *AtCoordinator) finish(ctx context.Context, xid string, status Status, branches []Branch) {
	if c.Metrics != nil {
		c.Metrics.Outcome(ctx, "at", status.String())
	}
	if status.IsTerminal() {
		log.Info(ctx, log.TagAppDef, "transaction: at resolved",
			log.String("xid", xid),
			log.String("status", status.String()),
			log.Int("branches", len(branches)))
	} else {
		log.Warn(ctx, log.TagAppDef, "transaction: at phase two failed",
			log.String("xid", xid),
			log.String("status", status.String()),
			log.Int("branches", len(branches)))
	}
}

// persist records the xid's current branches and status. Log write failures are
// logged, not returned: the in-process coordinator is authoritative while the
// process lives, and the resource-side undo logs remain the durable record.
func (c *AtCoordinator) persist(ctx context.Context, xid string, status Status) {
	if c.Store == nil {
		return
	}
	c.mu.Lock()
	branches := c.active[xid]
	c.mu.Unlock()
	c.persistBranches(ctx, xid, status, branches)
}

func (c *AtCoordinator) persistBranches(ctx context.Context, xid string, status Status, branches []Branch) {
	if c.Store == nil {
		return
	}
	done := make([]string, 0, len(branches))
	for _, b := range branches {
		done = append(done, b.ID())
	}
	entry := transaction.Log{
		ID:        xid,
		Mode:      transaction.ModeAT,
		Status:    int(status),
		Done:      done,
		UpdatedAt: time.Now(),
	}
	if err := c.Store.Save(ctx, entry); err != nil {
		log.Error(ctx, log.TagAppDef, err, "at: persist transaction log failed",
			log.String("xid", xid), log.String("status", status.String()))
	}
}

// take removes and returns the branches for xid, erroring if it is unknown. It
// makes resolution single-shot: a second Commit/Rollback of the same xid finds
// nothing and reports ErrUnknownTransaction.
func (c *AtCoordinator) take(xid string) ([]Branch, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	branches, ok := c.active[xid]
	if !ok {
		return nil, errutil.Explain(ErrUnknownTransaction, "xid %q", xid)
	}
	delete(c.active, xid)
	return branches, nil
}

// release frees the global lock for xid. A lock error is intentionally swallowed:
// the transaction has already been resolved and failing the whole operation on a
// lock-release error would be worse than a stranded lock, which a lock backend's
// own TTL / monitoring should reclaim.
func (c *AtCoordinator) release(ctx context.Context, xid string) {
	if c.Lock != nil {
		_ = c.Lock.Release(ctx, xid)
	}
}

// runPhase runs one branch phase under the retry policy and its standard span.
// The span's end func always fires with the phase's final error so failures are
// observable.
func (c *AtCoordinator) runPhase(ctx context.Context, xid string, b Branch, phase Phase,
	fn func(context.Context, string) error) error {

	ctx, end := transaction.BeginAtSpan(ctx, xid, b.ID(), phase.TxPhase())
	err := runWithPolicy(ctx, c.Retry, b.ID(), func(ctx context.Context) error {
		return fn(ctx, xid)
	})
	end(err)
	return err
}

// runWithPolicy runs fn once when the policy is zero, or under the bundled
// resilience "default" executor (retry, per-attempt timeout, ...) otherwise. It
// reuses [resilience.TimeoutRetry] so AT phase retries and outbound resilience share
// one knob set instead of duplicating retry logic here.
func runWithPolicy(ctx context.Context, p Retry, resource string, fn func(context.Context) error) error {
	if p.IsZero() {
		return fn(ctx)
	}
	factories, err := ratelimit.NewFactory([]ratelimit.Provider{ratelimit.NewLocalProvider()})
	if err != nil {
		return err
	}
	mgr, err := resilience.NewManager(factories)
	if err != nil {
		return err
	}
	if err := mgr.ApplyTimeoutRetry(resilience.TimeoutRetrySettings{Services: []resilience.TimeoutRetryService{{
		Service: resource,
		Rules: []resilience.TimeoutRetryRule{{
			ActionMatch:  matcher.ActionMatch{Exact: matcher.ServiceScopeAction},
			TimeoutRetry: resilience.TimeoutRetry{Retry: p},
		}},
	}}}); err != nil {
		return err
	}
	defer func() { _ = mgr.Close() }()
	exec := mgr.Wrap(resource, nil, resilience.TimeoutRetry{})
	op := chain.Operation{Service: resource}
	// Declaring a non-zero Retry on the coordinator is the caller's statement
	// that a branch phase may be repeated, so every business error is
	// retry-eligible unless the error itself opts out with Retryable() == false.
	_, err = chain.Run(ctx, exec, op, func(ctx context.Context, _ chain.Peer) (struct{}, error) {
		return struct{}{}, fn(ctx)
	}, chain.RetryOn(func(err error) bool {
		var r resilience.Retryable
		return !errors.As(err, &r) || r.Retryable()
	}))
	return err
}
