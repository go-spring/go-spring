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

// Package main shows the per-instance Driver seam: a custom Driver bean
// selected by the entry's ${driver} key wraps the bundled [StarterGormClickHouse.DefaultDriver]
// and customizes the returned *gormcore.DB — here installing an extra gorm
// plugin — without touching any other instance.
package main

import (
	"context"
	"fmt"

	"go-spring.org/cloud/governance/dataplane/outbound"
	"go-spring.org/cloud/smoke"
	"go-spring.org/spring/gs"
	gormcore "go-spring.org/starter-gorm"
	StarterGormClickHouse "go-spring.org/starter-gorm-clickhouse"
	"gorm.io/gorm"
)

type Service struct {
	DB *gormcore.DB `autowire:"primary"`
}

type greeting struct {
	ID      uint64 `gorm:"primaryKey"`
	Message string `gorm:"size:255"`
}

// tagPlugin is the extra gorm plugin installed by the custom driver. It rewrites
// every greeting on its way into the database, so the smoke can observe that
// the driver plugin ran.
type tagPlugin struct{}

func (tagPlugin) Name() string { return "example:tag-greeting" }

func (tagPlugin) Initialize(db *gorm.DB) error {
	return db.Callback().Create().Before("gorm:create").Register("example:tag-greeting", func(tx *gorm.DB) {
		if g, ok := tx.Statement.Dest.(*greeting); ok && g.Message != "" {
			g.Message = "customized:" + g.Message
		}
	})
}

// corpDriver is a per-instance Driver: it delegates to the bundled
// DefaultDriver, then installs the extra plugin on the returned DB. The entry
// selects it by name through its ${driver} key.
type corpDriver struct {
	StarterGormClickHouse.DefaultDriver
}

func (corpDriver) CreateClient(ctx context.Context, name string, c StarterGormClickHouse.Config, runtime *outbound.Runtime) (*gormcore.DB, error) {
	db, err := (StarterGormClickHouse.DefaultDriver{}).CreateClient(ctx, name, c, runtime)
	if err != nil {
		return nil, err
	}
	if err := db.Use(tagPlugin{}); err != nil {
		_ = db.Destroy()
		return nil, err
	}
	return db, nil
}

func init() {
	gs.Provide(func() StarterGormClickHouse.Driver { return corpDriver{} }).Name("corp")
}

func main() {
	// Here `s` is not referenced by any other object,
	// so we need to register it as a root object.
	gs.Provide(&Service{}).As[gs.Rooter]()

	smoke.Run(runTest, "Follow the README commands in another terminal.")
}

// runTest proves the driver's plugin is active on the configured client:
// create a row, read it back, and check the callback prefixed the message.
func runTest(ctx context.Context, ts *struct {
	Service *Service `autowire:""`
}) {
	s := ts.Service

	if err := s.DB.WithContext(ctx).Set("gorm:table_options", "ENGINE=MergeTree ORDER BY (id)").AutoMigrate(&greeting{}); err != nil {
		smoke.Fail("MIGRATE failed: %v", err)
	}
	g := greeting{ID: 1, Message: "hello"}
	if err := s.DB.WithContext(ctx).Create(&g).Error; err != nil {
		smoke.Fail("CREATE failed: %v", err)
	}

	var loaded greeting
	if err := s.DB.WithContext(ctx).First(&loaded, "id = ?", g.ID).Error; err != nil {
		smoke.Fail("READ failed: %v", err)
	}
	if loaded.Message != "customized:hello" {
		smoke.Fail("driver plugin did not run: message=%q", loaded.Message)
	}

	fmt.Println("Driver example OK: message=", loaded.Message)
}
