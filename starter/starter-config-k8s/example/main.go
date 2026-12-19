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

// This example demonstrates the Kubernetes ConfigMap configuration provider and
// the ConfigMap -> bean hot-reload link, using a connection pool as the consumer:
//
//  1. app.properties imports a ConfigMap through the "k8s" provider via
//     spring.config.import=optional:k8s:configmap/app-config?...
//  2. A connection pool binds the whole pool.* subtree to a single
//     gs.Dync[PoolConfig] field (see pool.go).
//  3. In a cluster the ConfigMap is read at startup and watched by an informer,
//     so an edit triggers a property refresh and the pool's bound field updates
//     without a restart; connections dialed under an older config are retired
//     on their next use. Outside a cluster the import is "optional:", so the
//     read is skipped, the pool runs on the field defaults, and the example
//     self-terminates cleanly.
package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"go-spring.org/log"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/smoke"
	_ "go-spring.org/starter-config-k8s"
	"go-spring.org/stdlib/errutil"
	// Blank-import registers the "k8s" config provider, consumable via
	// spring.config.import with live hot-reload.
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
		runTest(pool)
	}, "Follow the README commands in another terminal.")
}

// runTest dials a connection under whatever config is bound and self-terminates.
// Outside a cluster that is the field defaults; in a cluster it is whatever the
// ConfigMap holds, and a subsequent `kubectl edit configmap app-config` would
// hot-reload it (the next Get then retires connections dialed under the old
// config, see pool.go).
func runTest(p *Pool) {
	ctx := context.Background()
	cfg := p.Cfg.Value()
	fmt.Printf("pool config: %+v\n", cfg)
	log.Info(ctx, log.TagAppDef, "config-k8s example wired",
		log.String("pool.config", fmt.Sprintf("%+v", cfg)))

	// A connection is stamped with the config it was dialed under and is
	// reused while neither too old nor stale.
	c := p.Get()
	p.Put(c)
	if again := p.Get(); again != c {
		log.Error(ctx, log.TagAppDef, errutil.Explain(nil, "conn #%d should be reused, got #%d", c.ID, again.ID), "self-test failed")
		os.Exit(1)
	}
	fmt.Printf("conn #%d dialed with %+v and reused\n", c.ID, c.Cfg)
	p.Put(c)
	fmt.Println("pool self-test passed")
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
