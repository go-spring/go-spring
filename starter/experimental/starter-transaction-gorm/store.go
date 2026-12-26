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

package StarterTransactionGorm

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"go-spring.org/cloud/experimental/transaction"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// transactionLogRow is the persisted row for one mode-neutral transaction log,
// in table transaction_logs. The slice/map fields of a [transaction.Log] are
// stored JSON-encoded in text columns so the schema stays backend-agnostic (no
// array/JSON column types required). Status is the owning model's int enum and
// is indexed for the recovery scan; (mode, id) is the primary key so Saga and
// TCC instances can share the table without colliding.
type transactionLogRow struct {
	ID         string    `gorm:"primaryKey;column:id"`
	Mode       string    `gorm:"primaryKey;column:mode"`
	Method     string    `gorm:"column:method"`
	Status     int       `gorm:"column:status;index"`
	InProgress string    `gorm:"column:in_progress"`
	Done       string    `gorm:"column:done;type:text"`    // JSON-encoded []string
	Results    string    `gorm:"column:results;type:text"` // JSON-encoded map[string]any
	UpdatedAt  time.Time `gorm:"column:updated_at"`
}

// TableName pins the table name regardless of gorm's pluralization rules.
func (transactionLogRow) TableName() string { return "transaction_logs" }

// GormStore is a durable [transaction.Store] backed by a *gorm.DB. It lets a
// crashed application recover in-flight Saga and TCC instances after restart:
// the coordinators write progress here as they run, and the recovery scans read
// it back.
//
// JSON round-trip caveat: step Action / participant Try results are stored as
// JSON, so on recovery a value comes back in its JSON form — a number becomes
// float64, a struct becomes map[string]any, and so on, not its original Go type.
// Instances that must survive a crash should keep results JSON-friendly (ids,
// tokens and other scalars) and not rely on rich Go types in the second phase.
// The in-progress name is always recovered with a nil result, so it sidesteps
// this entirely.
// GormStore is the concrete durable store the starter registers, exported as
// transaction.Store at registration; the *gorm.DB it writes stays reachable.
type GormStore struct {
	DB *gorm.DB
}

var _ transaction.Store = (*GormStore)(nil)

// NewGormStore returns a durable [transaction.Store] backed by db. Migrate
// creates the transaction_logs table it writes to.
func NewGormStore(db *gorm.DB) *GormStore {
	return &GormStore{DB: db}
}

// Migrate creates the transaction_logs table on db if it does not exist. The
// table is model-neutral: saga, tcc and AT logs share it, keyed by (mode, id).
func Migrate(db *gorm.DB) error {
	return db.AutoMigrate(&transactionLogRow{})
}

// Save upserts log, keyed by (log.Mode, log.ID), overwriting any previous row.
func (s *GormStore) Save(ctx context.Context, log transaction.Log) error {
	row, err := toRow(log)
	if err != nil {
		return err
	}
	return s.DB.WithContext(ctx).
		Clauses(clause.OnConflict{UpdateAll: true}).
		Create(&row).Error
}

// Load returns the log for (mode, id), or [transaction.ErrLogNotFound].
func (s *GormStore) Load(ctx context.Context, mode transaction.Mode, id string) (transaction.Log, error) {
	var row transactionLogRow
	err := s.DB.WithContext(ctx).
		First(&row, "mode = ? AND id = ?", string(mode), id).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return transaction.Log{}, transaction.ErrLogNotFound
		}
		return transaction.Log{}, err
	}
	return fromRow(row)
}

// Delete removes the log for (mode, id); deleting an absent key is not an error.
func (s *GormStore) Delete(ctx context.Context, mode transaction.Mode, id string) error {
	return s.DB.WithContext(ctx).
		Delete(&transactionLogRow{}, "mode = ? AND id = ?", string(mode), id).Error
}

// List returns every log of mode, regardless of status. The owning model's
// recovery filters by its Status values.
func (s *GormStore) List(ctx context.Context, mode transaction.Mode) ([]transaction.Log, error) {
	var rows []transactionLogRow
	err := s.DB.WithContext(ctx).
		Where("mode = ?", string(mode)).
		Find(&rows).Error
	if err != nil {
		return nil, err
	}
	out := make([]transaction.Log, 0, len(rows))
	for _, row := range rows {
		log, err := fromRow(row)
		if err != nil {
			return nil, err
		}
		out = append(out, log)
	}
	return out, nil
}

// toRow encodes a Log into its persisted row form.
func toRow(log transaction.Log) (transactionLogRow, error) {
	done, err := encodeJSON(log.Done)
	if err != nil {
		return transactionLogRow{}, err
	}
	results, err := encodeJSON(log.Results)
	if err != nil {
		return transactionLogRow{}, err
	}
	updated := log.UpdatedAt
	if updated.IsZero() {
		updated = time.Now()
	}
	return transactionLogRow{
		ID:         log.ID,
		Mode:       string(log.Mode),
		Method:     log.Method,
		Status:     log.Status,
		InProgress: log.InProgress,
		Done:       done,
		Results:    results,
		UpdatedAt:  updated,
	}, nil
}

// fromRow decodes a persisted row back into a Log.
func fromRow(row transactionLogRow) (transaction.Log, error) {
	var done []string
	if err := decodeJSON(row.Done, &done); err != nil {
		return transaction.Log{}, err
	}
	var results map[string]any
	if err := decodeJSON(row.Results, &results); err != nil {
		return transaction.Log{}, err
	}
	return transaction.Log{
		ID:         row.ID,
		Mode:       transaction.Mode(row.Mode),
		Method:     row.Method,
		Status:     row.Status,
		InProgress: row.InProgress,
		Done:       done,
		Results:    results,
		UpdatedAt:  row.UpdatedAt,
	}, nil
}

// encodeJSON marshals v, returning "" for nil so an empty column round-trips to
// a nil slice/map rather than a spurious empty value.
func encodeJSON(v any) (string, error) {
	if v == nil {
		return "", nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// decodeJSON unmarshals s into dst, treating "" as "leave dst at its zero value".
func decodeJSON(s string, dst any) error {
	if s == "" {
		return nil
	}
	return json.Unmarshal([]byte(s), dst)
}
