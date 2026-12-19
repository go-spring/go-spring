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

// This example demonstrates the Nacos remote configuration provider and the
// data id -> bean hot-reload link, using a connection pool as the consumer:
//
//  1. app.properties imports config from Nacos via
//     spring.config.import=optional:nacos:127.0.0.1:8848/gs-config-demo?group=DEFAULT_GROUP&format=properties
//  2. A connection pool binds the whole pool.* subtree to a single
//     gs.Dync[PoolConfig] field (see pool.go).
//  3. The example publishes a new config to the data id; the provider's
//     change listener triggers a property refresh, and the pool's bound field
//     updates without a restart. Connections that exceed pool.max-conn-age or
//     were dialed under an older config are retired.
package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/nacos-group/nacos-sdk-go/v2/vo"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/smoke"
	_ "go-spring.org/starter-config-nacos"
	StarterNacos "go-spring.org/starter-nacos"
	"go-spring.org/stdlib/errutil"
	// Blank-import registers the "nacos" config provider, consumable via
	// spring.config.import with live hot-reload.
)

const (
	dataID    = "gs-config-demo"
	group     = "DEFAULT_GROUP"
	nacosAddr = "127.0.0.1:8848"
)

// Pool is the bean under test. It is registered as a root object so the
// container creates it eagerly and binds its gs.Dync[PoolConfig] field.
func main() {
	// Publish through the SDK's gRPC path so the example works on Nacos 2.x
	// and 3.x alike; 3.2+ removed the v1 HTTP config API.
	cli, err := StarterNacos.NewConfigClient(StarterNacos.Settings{
		Servers: []string{nacosAddr},
		Timeout: 5 * time.Second,
	})
	if err != nil {
		log.Error(context.Background(), log.TagAppDef, err, "create nacos config client failed")
		os.Exit(1)
	}
	defer func() { _ = cli.Close() }()

	poolBean := gs.Provide(&Pool{}).As[gs.Rooter]()
	pool := poolBean.Interface().(*Pool)
	// Print on every change so a manual run (-manual) can watch the hot-reload
	// happen; the self-test reads the field directly.
	pool.Cfg.OnChanged(func(newVal, oldVal PoolConfig) {
		fmt.Printf("pool config: %+v -> %+v\n", oldVal, newVal)
	})

	smoke.Main(func() {
		time.Sleep(500 * time.Millisecond)
		runPoolTest(pool, func(cfg PoolConfig) error { return publish(cli, cfg) })
	}, "Follow the README commands in another terminal.")
}

// publish writes the pool.* properties to the Nacos data id through the SDK's
// gRPC publish path (POST /nacos/v1/cs/configs is gone in Nacos 3.2+).
func publish(cli *StarterNacos.ConfigClient, cfg PoolConfig) error {
	ok, err := cli.PublishConfig(context.Background(), vo.ConfigParam{
		DataId:  dataID,
		Group:   group,
		Content: poolProperties(cfg),
	})
	if err != nil {
		return err
	}
	if !ok {
		return errutil.Explain(nil, "nacos publish returned false")
	}
	return nil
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
