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

package StarterTransactionATGorm

import (
	"context"
	"fmt"
	"time"

	"go-spring.org/cloud/experimental/transaction/at"
	"go-spring.org/log"
	"go-spring.org/stdlib/errutil"
)

// recoveryRunner resolves, at startup, the AT transactions a crash left behind.
// AT is two-phase: phase one commits the business data together with its undo
// log, and phase two either drops the undo log (commit) or restores the
// before-image and drops it (rollback). If the process dies between the phases,
// the undo-log rows survive.
//
// Recovery has two paths, tried in order:
//
//  1. The coordinator's durable log ([at.Coordinator.Recover]). When the
//     coordinator was built with a [transaction.Store], each global transaction's
//     branches and its commit/rollback decision were persisted. A recorded
//     commit is replayed as commit; a recorded rollback — or no decision at all,
//     which Seata resolves as rollback — is replayed as rollback.
//  2. The resource-side undo-log scan below. This is the only path when no
//     Store is configured, and it also catches undo-log rows whose global log is
//     missing. In this starter's single-process model no transaction is in
//     flight before Runners execute, so an orphaned undo-log row is rolled back.
//     The scan never rolls back a transaction whose recorded decision is commit
//     ([at.RecoverResult.CommitDecided]): the business data is already committed
//     and only its undo logs were left behind. When the transaction log cannot
//     be read the scan is skipped for the same reason.
//
// The enrolled branches come from the coordinator bean: each plugin enrolled
// itself with [at.Coordinator.Enroll] at Initialize time (during wiring), and
// this Runner executes after wiring, so the list is complete. This is why
// applications MUST install the plugin during bean construction (as the example
// does), not from inside a later Runner.
//
// Sharing the database between processes is outside the single-process
// contract; such deployments must configure a Store so the recorded decision
// wins, or set spring.transaction.at.recover-on-start=false and reconcile
// manually.
type recoveryRunner struct {
	coord at.Coordinator
}

// newRecoveryRunner is the constructor registered with the container.
func newRecoveryRunner(coord at.Coordinator) *recoveryRunner {
	return &recoveryRunner{coord: coord}
}

// Run recovers every enrolled database. It never fails startup: a database that
// cannot be scanned or an xid whose replay fails is logged (ERROR) and skipped,
// leaving its undo logs in place for manual recovery, so one bad database does
// not block the rest of the application.
func (r *recoveryRunner) Run(ctx context.Context) error {
	// Prefer the coordinator's durable log when one is configured: a recorded
	// commit decision must be replayed as commit, not inferred as an orphan
	// rollback. Without a Store this is a no-op and the resource scan below is
	// the only recovery path.
	res, err := r.coord.Recover(ctx)
	if err != nil {
		log.Error(ctx, log.TagAppDef, err, "at recovery: transaction-log recovery failed")
	}
	if !res.LogRead {
		// The transaction log could not be read, so a commit decision may exist
		// unseen; rolling back residual undo logs would undo committed data.
		err := errutil.Explain(err, "at recovery: transaction log unreadable")
		log.Error(ctx, log.TagAppDef, err, "at recovery: resource scan skipped (undo logs left for manual recovery)")
		return nil
	}
	commitDecided := make(map[string]struct{}, len(res.CommitDecided))
	for _, xid := range res.CommitDecided {
		commitDecided[xid] = struct{}{}
	}
	for _, b := range r.coord.Enrolled() {
		_ = recoverBranch(ctx, b, commitDecided)
	}
	return nil
}

// recoverBranch scans one enrolled database for orphaned undo logs and replays
// them. Xids in commitDecided are skipped: their transactions are already
// committed and only their undo logs remain, so they are left for the commit
// retry or manual cleanup, never rolled back. It logs a loud ERROR when orphans
// exist (count plus the oldest entry, the two numbers an operator needs to
// gauge exposure) before attempting recovery, so a failed replay has already
// been reported. A branch this gorm-specific starter does not recognize is
// logged and skipped.
func recoverBranch(ctx context.Context, b at.Branch, commitDecided map[string]struct{}) error {
	gb, ok := b.(*gormBranch)
	if !ok {
		err := errutil.Explain(nil, "at recovery: branch %s has unsupported type %T", b.ID(), b)
		log.Error(ctx, log.TagAppDef, err, "at recovery: skip non-gorm branch",
			log.String("branch", b.ID()),
			log.String("type", fmt.Sprintf("%T", b)))
		return nil
	}
	resource, db := gb.resource, gb.db

	var xids []string
	if err := db.Model(&undoRow{}).Distinct().Order("xid").
		Pluck("xid", &xids).Error; err != nil {
		log.Error(ctx, log.TagAppDef, err, "at recovery: scanning undo logs failed (orphaned entries, if any, are left for manual recovery)",
			log.String("resource", resource))
		return err
	}
	var orphans []string
	for _, xid := range xids {
		if _, ok := commitDecided[xid]; ok {
			err := errutil.Explain(nil, "at recovery: xid %s decided commit; its undo logs are left for manual cleanup", xid)
			log.Error(ctx, log.TagAppDef, err, "at recovery: skip rollback of a committed transaction",
				log.String("resource", resource),
				log.String("xid", xid))
			continue
		}
		orphans = append(orphans, xid)
	}
	if len(orphans) == 0 {
		if len(xids) == 0 {
			log.Debug(ctx, log.TagAppDef, "at recovery: no orphaned undo logs", func() []log.Field {
				return []log.Field{log.String("resource", resource)}
			})
		}
		return nil
	}

	var count int64
	var oldest time.Time
	if err := db.Model(&undoRow{}).Where("xid IN ?", orphans).Count(&count).Error; err == nil {
		oldest = time.Now()
		var first undoRow
		if err := db.Where("xid IN ?", orphans).Order("id").First(&first).Error; err == nil {
			oldest = first.CreatedAt
		}
	}
	err := errutil.Explain(nil, "found %d orphaned undo-log entries from a previous run", count)
	log.Error(ctx, log.TagAppDef, err, "at recovery: found orphaned undo-log entries from a previous run; rolling back",
		log.String("resource", resource),
		log.Int("entries", count),
		log.String("oldest", oldest.Format(time.RFC3339)),
		log.Int("transactions", len(orphans)))

	for _, xid := range orphans {
		if err := gb.Rollback(ctx, xid); err != nil {
			log.Error(ctx, log.TagAppDef, err, "at recovery: rolling back global transaction failed (undo logs kept for manual recovery)",
				log.String("resource", resource),
				log.String("xid", xid))
			continue
		}
		log.Info(ctx, log.TagAppDef, "at recovery: global transaction rolled back",
			log.String("resource", resource),
			log.String("xid", xid))
	}
	return nil
}
