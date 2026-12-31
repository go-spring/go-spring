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

import "time"

// Config binds ${spring.transaction.at}. It configures the AT
// distributed-transaction beans this starter contributes. The prefix sits under
// the shared spring.transaction capability namespace (alongside
// spring.transaction.saga and spring.transaction.tcc), so an application may
// enable several patterns side by side without a collision.
type Config struct {
	// Enabled turns the starter's beans on. It defaults to true, so a blank import
	// is enough; set it to false to import the module without contributing beans.
	Enabled bool `value:"${enabled:=true}"`

	// RecoverOnStart enables the startup crash-recovery scan: a gs.Runner reads
	// every AT-enrolled database's at_undo_log table and replays (rolls back) the
	// undo logs a crash left behind. In this starter's single-process model any
	// row found at boot is an orphan. Set it to false when the database is shared
	// with other processes and reconciliation is handled externally.
	RecoverOnStart bool `value:"${recover-on-start:=true}"`

	// Retry bounds how a branch's second-phase operation (commit or rollback) is
	// retried when it fails. Both phases are idempotent, so retrying is on by
	// default; see [RetryConfig].
	Retry RetryConfig `value:"${retry:=}"`
}

// RetryConfig is the retry policy for a branch's second-phase operation. The
// zero value of MaxRetries turns retries off, leaving a single attempt.
type RetryConfig struct {
	// MaxRetries is the number of extra attempts after the first failure. It
	// defaults to 3.
	MaxRetries int `value:"${max-retries:=3}" expr:"$ >= 0"`

	// Interval is the fixed wait before every retry; it does not grow from one
	// retry to the next. It defaults to 100ms, so the default policy adds at
	// most 300ms to a commit or rollback that keeps failing.
	Interval time.Duration `value:"${interval:=100ms}" expr:"int($) >= 0"`
}
