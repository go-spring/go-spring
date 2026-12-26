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

// Package main is the self-contained example for starter-gorm-sqlite: it opens
// an in-memory SQLite database, runs a migrate/CRUD/transaction round trip, and
// self-exits on success. No docker needed — SQLite is in-process.
package main

import (
	"context"
	"fmt"

	"go-spring.org/cloud/smoke"
	"go-spring.org/spring/gs"
	gormcore "go-spring.org/starter-gorm"
	_ "go-spring.org/starter-gorm-sqlite"
	"gorm.io/gorm"
)

type Service struct {
	DB *gormcore.DB `autowire:"primary"`
}

func main() {
	// Here `s` is not referenced by any other object,
	// so we need to register it as a root object.
	gs.Provide(&Service{}).As[gs.Rooter]()

	smoke.Run(runTest, "Follow the README commands in another terminal.")
}

type greeting struct {
	ID      uint   `gorm:"primaryKey"`
	Message string `gorm:"size:255"`
}

// runTest exercises the SQLite round trip: version query, auto-migrate,
// create/read/transaction-update.
func runTest(ctx context.Context, ts *struct {
	Service *Service `autowire:""`
}) {
	s := ts.Service

	var version string
	if err := s.DB.WithContext(ctx).Raw("SELECT sqlite_version()").Scan(&version).Error; err != nil {
		smoke.Fail("VERSION failed: %v", err)
	}

	if err := s.DB.WithContext(ctx).AutoMigrate(&greeting{}); err != nil {
		smoke.Fail("MIGRATE failed: %v", err)
	}
	g := greeting{Message: "hello"}
	if err := s.DB.WithContext(ctx).Create(&g).Error; err != nil {
		smoke.Fail("CREATE failed: %v", err)
	}

	// Transaction update: read then update inside a real gorm transaction.
	var loaded greeting
	if err := s.DB.WithContext(ctx).First(&loaded, 1).Error; err != nil || loaded.Message != "hello" {
		smoke.Fail("READ failed: err=%v, message=%v", err, loaded.Message)
	}
	if err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return tx.Model(&greeting{}).Where("id = 1").Update("message", "world").Error
	}); err != nil {
		smoke.Fail("TX failed: %v", err)
	}
	if err := s.DB.WithContext(ctx).First(&loaded, 1).Error; err != nil || loaded.Message != "world" {
		smoke.Fail("TX-READ failed: err=%v, message=%v", err, loaded.Message)
	}

	fmt.Println("SQLite round trip OK: sqlite_version=", version, "final=", loaded.Message)
}
