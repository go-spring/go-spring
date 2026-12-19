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

// Command example is starter-gorm-clickhouse's example: GORM AutoMigrate +
// CRUD + batch insert, plus discovery, outbound rate-limit governance,
// actuator health probes, and OTel always on with "otel" profile export to
// Jaeger.
package main

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/smoke"
	_ "go-spring.org/starter-actuator"
	gormcore "go-spring.org/starter-gorm"
	_ "go-spring.org/starter-gorm-clickhouse"
	_ "go-spring.org/starter-otel"
	otelsmoke "go-spring.org/starter-otel/smoke"
)

type KV struct {
	ID    uint64 `gorm:"primaryKey"`
	Key   string `gorm:"column:kkey"`
	Value string `gorm:"column:vvalue"`
}

func (KV) TableName() string { return "kv" }

type Service struct {
	DB          *gormcore.DB `autowire:"primary"`
	DiscoveryDB *gormcore.DB `autowire:"discovery"`
}

func main() {
	svrBean := gs.Provide(&Service{}).As[gs.Rooter]()

	smoke.Main(func() {
		time.Sleep(500 * time.Millisecond)
		runTest(svrBean.Interface().(*Service))
	}, "curl http://127.0.0.1:9370/readyz")
}

func runTest(s *Service) {
	clickhouseCRUD(s.DB)
	discoveryAndGovernance(s.DiscoveryDB)
	health()
	observability()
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

func discoveryAndGovernance(db *gormcore.DB) {
	var discVersion string
	if err := db.Raw("SELECT version()").Scan(&discVersion).Error; err != nil {
		smoke.Fail("discovery query: %v", err)
	}
	if discVersion == "" {
		smoke.Fail("discovery empty version")
	}
	fmt.Printf("discovery: clickhouse resolved via backend -> version=%s\n", discVersion)

	var admitted, rejected int
	for range 15 {
		var one int
		err := db.Raw("SELECT 1").Scan(&one).Error
		switch {
		case err == nil:
			admitted++
		case errors.Is(err, chain.ErrRateLimited):
			rejected++
		default:
			smoke.Fail("governance SELECT 1: %v", err)
		}
	}
	if rejected == 0 {
		smoke.Fail("rate limit ineffective: admitted=%d rejected=%d", admitted, rejected)
	}
	fmt.Printf("governance: rate limit admitted=%d rejected=%d\n", admitted+1, rejected)
}

func health() {
	const base = "http://127.0.0.1:9370"
	smoke.Get(base + "/health").AssertStatus(http.StatusOK)
	smoke.Get(base + "/readyz").AssertStatus(http.StatusOK)
	smoke.Get(base + "/startupz").AssertStatus(http.StatusOK)
	fmt.Println("health: actuator probes UP (gorm health.Indicator aggregated)")
}

func observability() {
	if err := otelsmoke.Verify("http://127.0.0.1:9370/metrics", "go_goroutine_count", "gorm-clickhouse-example"); err != nil {
		smoke.Fail("%v", err)
	}
}

func init() {
	var execDir string
	_, filename, _, ok := runtime.Caller(0)
	if ok {
		execDir = filepath.Dir(filename)
	}
	if err := os.Chdir(execDir); err != nil {
		panic(err)
	}
	workDir, err := os.Getwd()
	if err != nil {
		panic(err)
	}
	fmt.Println(workDir)
}
