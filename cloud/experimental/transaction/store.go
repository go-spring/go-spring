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

package transaction

import (
	"context"
	"errors"
	"maps"
	"sync"
	"time"
)

// Mode names the transaction model a log entry belongs to. It is the partition
// key of a [Store]: Saga, TCC and AT instances share one persistence seam — and
// a durable implementation may share one table — while remaining
// distinguishable. AT still keeps its undo logs beside the business data (the
// resource-side record of what to restore); its [Log] entry records the global
// instance and the phase-two decision, so a coordinator can recover in doubt
// transactions.
type Mode string

const (
	// ModeSaga is a Saga instance's log.
	ModeSaga Mode = "saga"

	// ModeTCC is a TCC transaction's log.
	ModeTCC Mode = "tcc"

	// ModeAT is an AT global transaction's log. The undo data itself stays in
	// the resource's undo-log table; this entry records the branches and the
	// commit/rollback decision.
	ModeAT Mode = "at"
)

// String renders the mode for logs and table columns.
func (m Mode) String() string { return string(m) }

// ErrLogNotFound is returned by [Store.Load] when no log exists for the
// requested (mode, id).
var ErrLogNotFound = errors.New("transaction: log not found")

// Log is the persisted state of one running or finished transaction instance —
// the mode-neutral log shared by Saga and TCC. A [Store] writes it as the
// coordinator makes progress and at the terminal outcome, so a recovering
// process can tell how far an instance got and which results it must feed to the
// second phase.
type Log struct {
	// ID is the instance's idempotency key.
	ID string

	// Mode is the transaction model this log belongs to. Together with ID it keys
	// the log, so a Saga and a TCC instance may reuse the same business id without
	// colliding.
	Mode Mode

	// Method is the logical method name the instance belongs to. Recovery uses it
	// to look the step/participant definitions back up in a [Registry], since the
	// log stores only progress data, not the (unpersistable) functions.
	Method string

	// Status is the owning model's status enum value. A [Store] never interprets
	// it; the model's recovery decides what it means.
	Status int

	// Done lists, in execution order, the names whose Action/Try succeeded.
	// Compensation/Cancel replays them in reverse; Confirm replays them forward.
	Done []string

	// InProgress is the name whose phase had started but was not confirmed
	// complete when the log was written (empty when none is in flight). Because a
	// crash may have interrupted it after a side effect, recovery replays it too —
	// with a nil result, since the phase's return value was never recorded.
	InProgress string

	// Results maps each done name to its Action/Try result, so the second phase
	// can target exactly what was created or reserved.
	Results map[string]any

	// UpdatedAt is when this log was written.
	UpdatedAt time.Time
}

// Store persists transaction logs. It is the single pluggable seam of this
// package family: the bundled [MemoryStore] keeps everything in process (enough
// for tests and single-process development), while a starter may register a
// durable Store to survive a crash — the [Coordinator] and the TCC coordinator
// are unchanged either way. A nil Store disables persistence, which is
// acceptable in development but not in production where a crash would strand a
// half-finished instance. Implementations must be safe for concurrent use.
//
// Logs are keyed by (Mode, ID): Load, Delete and List take the mode explicitly
// so one Store can serve both models without interpreting their Status values.
// A Store must round-trip every field of Log: the three models share the bean
// type, so a Store that drops a field silently breaks another model's recovery.
type Store interface {
	// Save writes (or overwrites) log, keyed by (log.Mode, log.ID).
	Save(ctx context.Context, log Log) error

	// Load returns the log for (mode, id), or [ErrLogNotFound] if absent.
	Load(ctx context.Context, mode Mode, id string) (Log, error)

	// Delete removes the log for (mode, id). Deleting an absent key is not an
	// error, so terminal cleanup is idempotent.
	Delete(ctx context.Context, mode Mode, id string) error

	// List returns every log of mode, regardless of status. A Store does not
	// interpret Status; each model's recovery filters the logs it owns.
	List(ctx context.Context, mode Mode) ([]Log, error)
}

// logKey is the in-process key of a stored log.
type logKey struct {
	mode Mode
	id   string
}

// MemoryStore is a zero-dependency, concurrency-safe in-process [Store]. State is
// lost when the process exits, so it does not provide crash recovery; back the
// Store with a durable implementation in production. The zero value is ready to
// use.
type MemoryStore struct {
	mu   sync.RWMutex
	logs map[logKey]Log
}

// Save implements [Store]. It stores a copy so later mutations of log by the
// caller do not alias stored state.
func (m *MemoryStore) Save(_ context.Context, log Log) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.logs == nil {
		m.logs = make(map[logKey]Log)
	}
	m.logs[logKey{mode: log.Mode, id: log.ID}] = cloneLog(log)
	return nil
}

// Load implements [Store]. It returns a copy, so the caller cannot mutate stored
// state through the returned log.
func (m *MemoryStore) Load(_ context.Context, mode Mode, id string) (Log, error) {
	m.mu.RLock()
	log, ok := m.logs[logKey{mode: mode, id: id}]
	m.mu.RUnlock()
	if !ok {
		return Log{}, ErrLogNotFound
	}
	return cloneLog(log), nil
}

// Delete implements [Store].
func (m *MemoryStore) Delete(_ context.Context, mode Mode, id string) error {
	m.mu.Lock()
	delete(m.logs, logKey{mode: mode, id: id})
	m.mu.Unlock()
	return nil
}

// List implements [Store], returning copies of every log in mode.
func (m *MemoryStore) List(_ context.Context, mode Mode) ([]Log, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []Log
	for key, log := range m.logs {
		if key.mode == mode {
			out = append(out, cloneLog(log))
		}
	}
	return out, nil
}

// cloneLog deep-copies the slice/map fields so stored and returned logs do not
// share backing arrays with the caller.
func cloneLog(log Log) Log {
	if log.Done != nil {
		log.Done = append([]string(nil), log.Done...)
	}
	if log.Results != nil {
		results := make(map[string]any, len(log.Results))
		maps.Copy(results, log.Results)
		log.Results = results
	}
	return log
}
