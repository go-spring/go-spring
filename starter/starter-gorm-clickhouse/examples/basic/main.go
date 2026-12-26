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

// Package main is starter-gorm-clickhouse's basic example: GORM AutoMigrate,
// CRUD and a batch insert against ClickHouse. Discovery, governance and
// observability each live in their own sibling example.
package main

import (
	"context"
	"fmt"

	"go-spring.org/cloud/smoke"
	"go-spring.org/spring/gs"
	gormcore "go-spring.org/starter-gorm"
	_ "go-spring.org/starter-gorm-clickhouse"
)

type KV struct {
	ID    uint64 `gorm:"primaryKey"`
	Key   string `gorm:"column:kkey"`
	Value string `gorm:"column:vvalue"`
}

func (KV) TableName() string { return "kv" }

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
	clickhouseCRUD(ts.Service.DB)
}

func clickhouseCRUD(db *gormcore.DB) {
	var version string
	if err := db.Raw("SELECT version()").Scan(&version).Error; err != nil {
		smoke.Fail("query version: %v", err)
	}
	if version == "" {
		smoke.Fail("empty version")
	}

	if err := db.Migrator().DropTable(&KV{}); err != nil {
		smoke.Fail("drop table: %v", err)
	}
	if err := db.Set("gorm:table_options", "ENGINE=MergeTree ORDER BY (id)").AutoMigrate(&KV{}); err != nil {
		smoke.Fail("auto migrate: %v", err)
	}
	if !db.Migrator().HasTable(&KV{}) {
		smoke.Fail("table not created")
	}

	if err := db.Create(&KV{ID: 1, Key: "key", Value: "value"}).Error; err != nil {
		smoke.Fail("create: %v", err)
	}
	var got KV
	if err := db.First(&got, "kkey = ?", "key").Error; err != nil {
		smoke.Fail("first: %v", err)
	}
	if got.Value != "value" {
		smoke.Fail("unexpected value after create: %q", got.Value)
	}

	batch := []KV{
		{ID: 2, Key: "k2", Value: "v2"},
		{ID: 3, Key: "k3", Value: "v3"},
	}
	if err := db.Create(&batch).Error; err != nil {
		smoke.Fail("batch create: %v", err)
	}
	var count int64
	if err := db.Model(&KV{}).Count(&count).Error; err != nil {
		smoke.Fail("count: %v", err)
	}
	if count < 3 {
		smoke.Fail("unexpected row count: %d", count)
	}
	fmt.Printf("gorm-clickhouse: version=%s count=%d (AutoMigrate/CRUD/Batch OK)\n", version, count)
}
