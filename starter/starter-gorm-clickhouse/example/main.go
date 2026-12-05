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
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	"go-spring.org/spring/gs"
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
	DB          *gormcore.DB `autowire:"clickhouse.primary"`
	DiscoveryDB *gormcore.DB `autowire:"clickhouse.discovery"`
}

func main() {
	svrBean := gs.Provide(&Service{}).Export(gs.As[gs.Rooter]())

	gs.RunSmoke(func() {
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
		fail("query version: %v", err)
	}
	if version == "" {
		fail("empty version")
	}

	if err := db.Migrator().DropTable(&KV{}); err != nil {
		fail("drop table: %v", err)
	}
	if err := db.Set("gorm:table_options", "ENGINE=MergeTree ORDER BY (id)").AutoMigrate(&KV{}); err != nil {
		fail("auto migrate: %v", err)
	}
	if !db.Migrator().HasTable(&KV{}) {
		fail("table not created")
	}

	if err := db.Create(&KV{ID: 1, Key: "key", Value: "value"}).Error; err != nil {
		fail("create: %v", err)
	}
	var got KV
	if err := db.First(&got, "kkey = ?", "key").Error; err != nil {
		fail("first: %v", err)
	}
	if got.Value != "value" {
		fail("unexpected value after create: %q", got.Value)
	}

	batch := []KV{
		{ID: 2, Key: "k2", Value: "v2"},
		{ID: 3, Key: "k3", Value: "v3"},
	}
	if err := db.Create(&batch).Error; err != nil {
		fail("batch create: %v", err)
	}
	var count int64
	if err := db.Model(&KV{}).Count(&count).Error; err != nil {
		fail("count: %v", err)
	}
	if count < 3 {
		fail("unexpected row count: %d", count)
	}
	fmt.Printf("gorm-clickhouse: version=%s count=%d (AutoMigrate/CRUD/Batch OK)\n", version, count)
}

func discoveryAndGovernance(db *gormcore.DB) {
	var discVersion string
	if err := db.Raw("SELECT version()").Scan(&discVersion).Error; err != nil {
		fail("discovery query: %v", err)
	}
	if discVersion == "" {
		fail("discovery empty version")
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
			fail("governance SELECT 1: %v", err)
		}
	}
	if rejected == 0 {
		fail("rate limit ineffective: admitted=%d rejected=%d", admitted, rejected)
	}
	fmt.Printf("governance: rate limit admitted=%d rejected=%d\n", admitted+1, rejected)
}

func health() {
	const base = "http://127.0.0.1:9370"
	mustStatus(base+"/health", http.StatusOK)
	mustStatus(base+"/readyz", http.StatusOK)
	mustStatus(base+"/startupz", http.StatusOK)
	fmt.Println("health: actuator probes UP (gorm health.Indicator aggregated)")
}

func observability() {
	if err := otelsmoke.Verify("http://127.0.0.1:9370/metrics", "go_goroutine_count", "gorm-clickhouse-example"); err != nil {
		fail("%v", err)
	}
}

func mustStatus(url string, want int) {
	resp, err := http.Get(url)
	if err != nil {
		fail("request %s: %v", url, err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != want {
		fail("unexpected status for %s: got %d want %d", url, resp.StatusCode, want)
	}
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "FAIL: "+format+"\n", args...)
	os.Exit(1)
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
