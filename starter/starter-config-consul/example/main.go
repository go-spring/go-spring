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

// This example demonstrates the Consul remote configuration provider and the
// KV -> bean hot-reload link, using a connection pool as the consumer:
//
//  1. app.properties imports config from a Consul KV path via
//     spring.config.import=optional:consul:127.0.0.1:8500/gs-config-demo?format=properties
//  2. A connection pool binds the whole pool.* subtree to a single
//     gs.Dync[PoolConfig] field (see pool.go).
//  3. The example publishes a new config to the KV path; the provider's
//     watcher observes the KV index bump and triggers a property refresh, and the pool's bound field
//     updates without a restart. Connections that exceed pool.max-conn-age or
//     were dialed under an older config are retired.
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/hashicorp/consul/api"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/smoke"
	_ "go-spring.org/starter-config-consul"
	// Blank-import registers the "consul" config provider, consumable via
	// spring.config.import with live hot-reload.
)

const (
	kvKey      = "gs-config-demo"
	consulAddr = "127.0.0.1:8500"
)

// Pool is the bean under test. It is registered as a root object so the
// container creates it eagerly and binds its gs.Dync[PoolConfig] field.
func main() {
	poolBean := gs.Provide(&Pool{}).As[gs.Rooter]()
	pool := poolBean.Interface().(*Pool)
	// Print on every change so a manual run (-manual) can watch the hot-reload
	// happen; the self-test reads the field directly.
	pool.Cfg.OnChanged(func(newVal, oldVal PoolConfig) {
		fmt.Printf("pool config: %+v -> %+v\n", oldVal, newVal)
	})

	smoke.Main(func() {
		time.Sleep(500 * time.Millisecond)
		runPoolTest(pool, publish)
	}, "Follow the README commands in another terminal.")
}

// publish writes the pool.* properties to the Consul KV path.
func publish(cfg PoolConfig) error {
	cli, err := api.NewClient(&api.Config{Address: consulAddr, Scheme: "http"})
	if err != nil {
		return err
	}
	_, err = cli.KV().Put(&api.KVPair{
		Key:   kvKey,
		Value: []byte(poolProperties(cfg)),
	}, nil)
	return err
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
