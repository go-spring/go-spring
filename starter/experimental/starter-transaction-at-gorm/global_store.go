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
	"encoding/json"
	"errors"
	"time"

	"go-spring.org/cloud/experimental/transaction"
	"go-spring.org/stdlib/errutil"
	"gorm.io/gorm"
)

// globalLogTableName is the table holding the AT coordinator's global log: one
// row per global transaction, recording its branches and phase-two decision.
// The undo data itself stays in at_undo_log, beside the business data.
const globalLogTableName = "at_global_log"

// globalLogRow is one persisted global transaction. Mode+ID is the key, so one
// table can serve saga/tcc/at logs if a deployment points them at the same
// database.
type globalLogRow struct {
	ID        string    `gorm:"primaryKey;column:id"`
	Mode      string    `gorm:"primaryKey;column:mode"`
	Status    int       `gorm:"column:status"`
	Done      string    `gorm:"column:done"` // JSON array of branch ids
	UpdatedAt time.Time `gorm:"column:updated_at"`
}

// TableName pins the table name regardless of gorm's pluralization rules.
func (globalLogRow) TableName() string { return globalLogTableName }

// gormStore is the gorm-backed [transaction.Store]. It is deliberately
// model-neutral: Status is stored as an int the store never interprets, and Done
// is a JSON array, so the same table can serve the Saga and TCC coordinators.
type gormStore struct {
	db *gorm.DB
}

// NewStore returns a [transaction.Store] backed by db. Pass it to
// at.WithStore when building the coordinator; Migrate creates the table.
func NewStore(db *gorm.DB) transaction.Store {
	return &gormStore{db: db}
}

// Save writes (or overwrites) the log keyed by (Mode, ID).
func (s *gormStore) Save(ctx context.Context, log transaction.Log) error {
	done, err := json.Marshal(log.Done)
	if err != nil {
		return errutil.Explain(err, "at store: encode done list failed")
	}
	row := globalLogRow{
		ID:        log.ID,
		Mode:      string(log.Mode),
		Status:    log.Status,
		Done:      string(done),
		UpdatedAt: log.UpdatedAt,
	}
	if row.UpdatedAt.IsZero() {
		row.UpdatedAt = time.Now()
	}
	if err := s.db.WithContext(ctx).Save(&row).Error; err != nil {
		return errutil.Explain(err, "at store: save %s/%s failed", log.Mode, log.ID)
	}
	return nil
}

// Load returns the log for (mode, id), or [transaction.ErrLogNotFound].
func (s *gormStore) Load(ctx context.Context, mode transaction.Mode, id string) (transaction.Log, error) {
	var row globalLogRow
	err := s.db.WithContext(ctx).
		Where("mode = ? AND id = ?", string(mode), id).
		First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return transaction.Log{}, transaction.ErrLogNotFound
	}
	if err != nil {
		return transaction.Log{}, errutil.Explain(err, "at store: load %s/%s failed", mode, id)
	}
	return rowToLog(row)
}

// Delete removes the log for (mode, id); deleting an absent key is not an error.
func (s *gormStore) Delete(ctx context.Context, mode transaction.Mode, id string) error {
	err := s.db.WithContext(ctx).
		Where("mode = ? AND id = ?", string(mode), id).
		Delete(&globalLogRow{}).Error
	if err != nil {
		return errutil.Explain(err, "at store: delete %s/%s failed", mode, id)
	}
	return nil
}

// List returns every log of mode, regardless of Status.
func (s *gormStore) List(ctx context.Context, mode transaction.Mode) ([]transaction.Log, error) {
	var rows []globalLogRow
	if err := s.db.WithContext(ctx).Where("mode = ?", string(mode)).Find(&rows).Error; err != nil {
		return nil, errutil.Explain(err, "at store: list %s failed", mode)
	}
	logs := make([]transaction.Log, 0, len(rows))
	for _, row := range rows {
		log, err := rowToLog(row)
		if err != nil {
			return nil, err
		}
		logs = append(logs, log)
	}
	return logs, nil
}

func rowToLog(row globalLogRow) (transaction.Log, error) {
	log := transaction.Log{
		ID:        row.ID,
		Mode:      transaction.Mode(row.Mode),
		Status:    row.Status,
		UpdatedAt: row.UpdatedAt,
	}
	if row.Done != "" {
		if err := json.Unmarshal([]byte(row.Done), &log.Done); err != nil {
			return transaction.Log{}, errutil.Explain(err, "at store: decode done list for %s/%s failed", row.Mode, row.ID)
		}
	}
	return log, nil
}
