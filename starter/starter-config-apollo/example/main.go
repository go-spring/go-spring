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

// This example demonstrates the Apollo remote configuration provider and the
// namespace -> bean hot-reload link, using a connection pool as the consumer:
//
//  1. app.properties imports config from a mock Apollo service started by this
//     example via spring.config.import=optional:apollo:.../application?appId=demo
//     (no docker, no real Apollo stack).
//  2. A connection pool binds the whole pool.* subtree to a single
//     gs.Dync[PoolConfig] field (see pool.go).
//  3. The example publishes new values to the mock; agollo's long poll returns
//     on the notification id bump, the starter triggers a property refresh, and
//     the pool's bound field updates without a restart. Connections that exceed
//     pool.max-conn-age or were dialed under an older config are retired.
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"go-spring.org/spring/gs"
	"go-spring.org/spring/smoke"
	_ "go-spring.org/starter-config-apollo"
	// Blank-import registers the "apollo" config provider, consumable via
	// spring.config.import with live hot-reload.
)

// Pool is the bean under test. It is registered as a root object so the
// container creates it eagerly and binds its gs.Dync[PoolConfig] field.
func main() {
	mockConfigService()

	poolBean := gs.Provide(&Pool{}).As[gs.Rooter]()
	pool := poolBean.Interface().(*Pool)
	// Print on every change so a manual run (-manual) can watch the hot-reload
	// happen; the self-test reads the field directly.
	pool.Cfg.OnChanged(func(newVal, oldVal PoolConfig) {
		fmt.Printf("pool config: %+v -> %+v\n", oldVal, newVal)
	})

	smoke.Main(func() {
		time.Sleep(500 * time.Millisecond)
		runPoolTest(pool, func(cfg PoolConfig) error {
			store.set(cfg)
			return nil
		})
	}, "Follow the README commands in another terminal.")
}

// init sets the working directory of the application to the directory
// where this source file resides.
// This ensures that any relative file operations are based on the source file location,
// not the process launch path.
func init() {
	var execDir string
	_, filename, _, ok := runtime.Caller(0)
	if ok {
		execDir = filepath.Dir(filename)
	}
	err := os.Chdir(execDir)
	if err != nil {
		panic(err)
	}
	workDir, err := os.Getwd()
	if err != nil {
		panic(err)
	}
	fmt.Println(workDir)
}
