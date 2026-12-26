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

// Package main is starter-gorm-mysql's basic example: GORM AutoMigrate + CRUD
// and a transaction against MySQL. Discovery, governance and observability each
// live in their own sibling example.
package main

import (
	"context"
	"fmt"

	"go-spring.org/cloud/smoke"
	"go-spring.org/spring/gs"
	gormcore "go-spring.org/starter-gorm"
	_ "go-spring.org/starter-gorm-mysql"
	"gorm.io/gorm"
)

// KV is a small demo model. `key` and `value` are reserved words in MySQL,
// so we map the columns to `kkey` / `vvalue` via GORM tags.
type KV struct {
	ID    uint   `gorm:"primaryKey"`
	Key   string `gorm:"column:kkey;size:64;uniqueIndex"`
	Value string `gorm:"column:vvalue;size:255"`
}

type Service struct {
	DB *gormcore.DB `autowire:"primary"`
}

func main() {
	gs.Provide(&Service{}).As[gs.Rooter]()

	smoke.Run(runTest, "the CRUD smoke runs once on startup and exits.")
}

func runTest(ctx context.Context, ts *struct {
	Service *Service `autowire:""`
}) {
	mysqlCRUD(ts.Service.DB)
}

func mysqlCRUD(db *gormcore.DB) {
	var version string
	if err := db.Raw("SELECT VERSION()").Scan(&version).Error; err != nil {
		smoke.Fail("query version: %v", err)
	}
	if version == "" {
		smoke.Fail("empty version")
	}

	if err := db.Migrator().DropTable(&KV{}); err != nil {
		smoke.Fail("drop table: %v", err)
	}
	if err := db.AutoMigrate(&KV{}); err != nil {
		smoke.Fail("auto migrate: %v", err)
	}
	if !db.Migrator().HasTable(&KV{}) {
		smoke.Fail("table not created")
	}

	if err := db.Create(&KV{Key: "key", Value: "value"}).Error; err != nil {
		smoke.Fail("create: %v", err)
	}
	var got KV
	if err := db.First(&got, "kkey = ?", "key").Error; err != nil {
		smoke.Fail("first: %v", err)
	}
	if got.Value != "value" {
		smoke.Fail("unexpected value after create: %q", got.Value)
	}

	err := db.Transaction(func(tx *gorm.DB) error {
		return tx.Model(&KV{}).Where("kkey = ?", "key").Update("vvalue", "value2").Error
	})
	if err != nil {
		smoke.Fail("transaction: %v", err)
	}
	var updated KV
	if err := db.First(&updated, "kkey = ?", "key").Error; err != nil {
		smoke.Fail("first (post-tx): %v", err)
	}
	if updated.Value != "value2" {
		smoke.Fail("unexpected value after tx: %q", updated.Value)
	}
	fmt.Printf("gorm-mysql: version=%s kv=%s (AutoMigrate/CRUD/Transaction OK)\n", version, updated.Value)
}
