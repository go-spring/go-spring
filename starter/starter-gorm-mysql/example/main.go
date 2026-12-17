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

// Command example is starter-gorm-mysql's example: GORM CRUD + transactions,
// plus the framework capabilities every starter composes the same way
// (discovery, outbound rate-limit governance, actuator health probes, and OTel
// always on with "otel" profile export to Jaeger).
package main

import (
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"time"

	"go-spring.org/cloud/discovery"
	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	"go-spring.org/spring/gs"
	_ "go-spring.org/starter-actuator" // aggregates the gorm health.Indicator on :9370
	gormcore "go-spring.org/starter-gorm"
	_ "go-spring.org/starter-gorm-mysql"
	_ "go-spring.org/starter-otel"
	otelsmoke "go-spring.org/starter-otel/smoke"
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
	DB          *gormcore.DB `autowire:"primary"`
	DiscoveryDB *gormcore.DB `autowire:"discovery"`
}

func main() {
	svrBean := gs.Provide(&Service{}).As[gs.Rooter]()

	gs.RunSmoke(func() {
		time.Sleep(500 * time.Millisecond)
		runTest(svrBean.Interface().(*Service))
	}, "curl http://127.0.0.1:9370/readyz")
}

func runTest(s *Service) {
	mysqlCRUD(s.DB)
	discoveryAndGovernance(s.DiscoveryDB)
	discoverySwitch(s.DiscoveryDB)
	health()
	observability()
}

func mysqlCRUD(db *gormcore.DB) {
	var version string
	if err := db.Raw("SELECT VERSION()").Scan(&version).Error; err != nil {
		fail("query version: %v", err)
	}
	if version == "" {
		fail("empty version")
	}

	if err := db.Migrator().DropTable(&KV{}); err != nil {
		fail("drop table: %v", err)
	}
	if err := db.AutoMigrate(&KV{}); err != nil {
		fail("auto migrate: %v", err)
	}
	if !db.Migrator().HasTable(&KV{}) {
		fail("table not created")
	}

	if err := db.Create(&KV{Key: "key", Value: "value"}).Error; err != nil {
		fail("create: %v", err)
	}
	var got KV
	if err := db.First(&got, "kkey = ?", "key").Error; err != nil {
		fail("first: %v", err)
	}
	if got.Value != "value" {
		fail("unexpected value after create: %q", got.Value)
	}

	err := db.Transaction(func(tx *gorm.DB) error {
		return tx.Model(&KV{}).Where("kkey = ?", "key").Update("vvalue", "value2").Error
	})
	if err != nil {
		fail("transaction: %v", err)
	}
	var updated KV
	if err := db.First(&updated, "kkey = ?", "key").Error; err != nil {
		fail("first (post-tx): %v", err)
	}
	if updated.Value != "value2" {
		fail("unexpected value after tx: %q", updated.Value)
	}
	fmt.Printf("gorm-mysql: version=%s kv=%s (AutoMigrate/CRUD/Transaction OK)\n", version, updated.Value)
}

func discoveryAndGovernance(db *gormcore.DB) {
	// First query proves the discovery backend resolved mysql-cluster.
	var discVersion string
	if err := db.Raw("SELECT VERSION()").Scan(&discVersion).Error; err != nil {
		fail("discovery query: %v", err)
	}
	if discVersion == "" {
		fail("discovery empty version")
	}
	fmt.Printf("discovery: mysql resolved via backend -> version=%s\n", discVersion)

	// Burst against the same service trips the rate limit in conf/ratelimit.properties.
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

// discoverySwitch proves the running client follows the naming service: the
// discovery backend republishes the service's address (the emergency "switch the
// whole cluster" move) and the very next statement reaches the new endpoint,
// with no restart and no new client. The second endpoint is a local TCP proxy
// that forwards to the real MySQL and counts connections, so the assertion is
// about WHERE the statement went — a failed switch would keep hitting the real
// pool and the proxy count would stay zero.
func discoverySwitch(db *gormcore.DB) {
	const realEndpoint = "127.0.0.1:3306"

	// The previous step exhausted the instant rate budget; let it refill.
	time.Sleep(1200 * time.Millisecond)

	proxyAddr, proxied, stop := startProxy(realEndpoint)
	defer stop()

	var one int
	if err := db.Raw("SELECT 1").Scan(&one).Error; err != nil {
		fail("discovery switch baseline: %v", err)
	}
	if n := proxied.Load(); n != 0 {
		fail("proxy hit before the switch: %d", n)
	}

	discoveryBackend.set(discovery.Endpoint{Addr: proxyAddr, Healthy: true, Weight: 1})
	if err := db.Raw("SELECT 42").Scan(&one).Error; err != nil {
		fail("discovery switch to proxy endpoint: %v", err)
	}
	if one != 42 {
		fail("switched query returned %d", one)
	}
	if proxied.Load() == 0 {
		fail("address republish not followed: statement still went to the old endpoint")
	}

	// A transaction on the republished endpoint: one connection, no retry.
	err := db.Transaction(func(tx *gorm.DB) error {
		var v int
		if err := tx.Raw("SELECT 7").Scan(&v).Error; err != nil {
			return err
		}
		if v != 7 {
			return fmt.Errorf("tx SELECT 7 returned %d", v)
		}
		return nil
	})
	if err != nil {
		fail("transaction on switched endpoint: %v", err)
	}

	discoveryBackend.set(discovery.Endpoint{Addr: realEndpoint, Healthy: true, Weight: 1})
	before := proxied.Load()
	if err := db.Raw("SELECT 1").Scan(&one).Error; err != nil {
		fail("discovery switch back: %v", err)
	}
	if n := proxied.Load(); n != before {
		fail("switch back not followed: statement still went through the proxy")
	}
	fmt.Printf("discovery switch: endpoint republished %s -> %s -> %s, gorm followed live\n",
		realEndpoint, proxyAddr, realEndpoint)
}

// startProxy runs a TCP forwarder to target and counts accepted connections.
func startProxy(target string) (addr string, conns *atomic.Int64, stop func()) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		fail("start proxy: %v", err)
	}
	conns = &atomic.Int64{}
	done := make(chan struct{})
	go func() {
		for {
			src, err := ln.Accept()
			if err != nil {
				close(done)
				return
			}
			conns.Add(1)
			go func() {
				defer src.Close()
				dst, err := net.Dial("tcp", target)
				if err != nil {
					return
				}
				defer dst.Close()
				go io.Copy(dst, src)
				_, _ = io.Copy(src, dst)
			}()
		}
	}()
	return ln.Addr().String(), conns, func() {
		_ = ln.Close()
		<-done
	}
}

func health() {
	const base = "http://127.0.0.1:9370"
	mustStatus(base+"/health", http.StatusOK)
	mustStatus(base+"/readyz", http.StatusOK)
	mustStatus(base+"/startupz", http.StatusOK)
	fmt.Println("health: actuator probes UP (gorm health.Indicator aggregated)")
}

func observability() {
	if err := otelsmoke.Verify("http://127.0.0.1:9370/metrics", "go_goroutine_count", "gorm-mysql-example"); err != nil {
		fail("%v", err)
	}
	// The GORM observe plugin reports every query as an operation metric
	// labelled db.system / db.operation. No per-component instrumentation
	// code exists anywhere in this example: importing starter-otel and
	// starter-gorm-mysql is the whole wiring, and the CRUD above is what
	// produced these series.
	resp, err := http.Get("http://127.0.0.1:9370/metrics") //nolint:gosec // the example scrapes its own actuator
	if err != nil {
		fail("scrape metrics: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if !strings.Contains(string(body), `db_client_operation_duration_seconds_count{db_operation="create",db_system="mysql"`) {
		fail("metrics carry no db_client_operation_duration series for db_system=mysql / db_operation=create")
	}
	fmt.Println("observability: db operation metrics exported with db.system=mysql")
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
