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

// Package main shows the observability signal a GORM client produces with no
// application-side instrumentation: importing starter-otel and
// starter-actuator is the whole wiring. Every operation is declared by the
// observe plugin as a db.client operation metric (db.system / db.operation),
// and the connection-pool counters are read directly through gormcore.Stats
// and (*DB).Stats without OTel.
package main

import (
	"context"
	"fmt"

	"go-spring.org/cloud/smoke"
	"go-spring.org/cloud/smoke/metrics"
	"go-spring.org/cloud/smoke/telemetry"
	"go-spring.org/spring/gs"
	_ "go-spring.org/starter-actuator"
	gormcore "go-spring.org/starter-gorm"
	_ "go-spring.org/starter-gorm-clickhouse"
	_ "go-spring.org/starter-otel"
)

type Service struct {
	DB *gormcore.DB `autowire:"primary"`
}

type greeting struct {
	ID      uint64 `gorm:"primaryKey"`
	Message string `gorm:"size:255"`
}

func (greeting) TableName() string { return "obs_greeting" }

func main() {
	gs.Provide(&Service{}).As[gs.Rooter]()

	smoke.Run(runTest, "curl http://127.0.0.1:9370/metrics")
}

func runTest(ctx context.Context, ts *struct {
	Service *Service `autowire:""`
}) {
	s := ts.Service

	if err := s.DB.WithContext(ctx).Migrator().DropTable(&greeting{}); err != nil {
		smoke.Fail("DROP failed: %v", err)
	}
	if err := s.DB.WithContext(ctx).Set("gorm:table_options", "ENGINE=MergeTree ORDER BY (id)").AutoMigrate(&greeting{}); err != nil {
		smoke.Fail("MIGRATE failed: %v", err)
	}
	if err := s.DB.WithContext(ctx).Create(&greeting{ID: 1, Message: "hello"}).Error; err != nil {
		smoke.Fail("CREATE failed: %v", err)
	}

	if err := telemetry.Verify("http://127.0.0.1:9370/metrics", "go_goroutine_count", "gorm-clickhouse-observability-example"); err != nil {
		smoke.Fail("%v", err)
	}
	body := smoke.Get("http://127.0.0.1:9370/metrics").Body
	if !metrics.Has(body, "db_client_operation_duration_seconds_count", map[string]string{"db_operation": "create", "db_system": "clickhouse"}) {
		smoke.Fail("metrics carry no db_client_operation_duration series for db_system=clickhouse / db_operation=create")
	}

	st, err := gormcore.Stats(s.DB.DB)
	if err != nil {
		smoke.Fail("pool stats: %v", err)
	}
	if st.MaxOpenConnections != 10 || st.OpenConnections == 0 {
		smoke.Fail("unexpected pool stats: max-open=%d open=%d", st.MaxOpenConnections, st.OpenConnections)
	}
	if got := s.DB.Stats(); got != st {
		smoke.Fail("wrapped Stats differs from gormcore.Stats: got=%+v want=%+v", got, st)
	}

	fmt.Println("observability OK: db metrics + pool stats open_idle_inuse=", st.OpenConnections, st.Idle, st.InUse)
}
