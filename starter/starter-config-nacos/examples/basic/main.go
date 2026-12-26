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
	"time"

	"github.com/nacos-group/nacos-sdk-go/v2/vo"
	"go-spring.org/cloud/smoke"
	"go-spring.org/log"
	"go-spring.org/spring/gs"

	// Blank-import registers the "nacos" config provider, consumable via
	// spring.config.import with live hot-reload.
	_ "go-spring.org/starter-config-nacos"
	StarterNacos "go-spring.org/starter-nacos"
	"go-spring.org/stdlib/errutil"
)

const (
	dataID    = "gs-config-demo"
	group     = "DEFAULT_GROUP"
	nacosAddr = "127.0.0.1:8848"
)

// Pool is the bean under test. It is registered as a root object so the
// container creates it eagerly and binds its gs.Dync[PoolConfig] field.
func main() {
	pool := &Pool{}
	// Print on every change so a manual run (-manual) can watch the hot-reload
	// happen; the self-test reads the field directly.
	pool.Cfg.OnChanged(func(ctx context.Context, newVal, oldVal PoolConfig) {
		fmt.Printf("pool config: %+v -> %+v\n", oldVal, newVal)
	})
	gs.Provide(pool).As[gs.Rooter]()

	smoke.Run(runTest, "Follow the README commands in another terminal.")
}

// runTest drives the pool through the hot-reload scenario in poolflow.go,
// publishing each config to the Nacos data id through the SDK's gRPC path so
// the example works on Nacos 2.x and 3.x alike; 3.2+ removed the v1 HTTP
// config API.
func runTest(ctx context.Context, ts *struct {
	Pool *Pool `autowire:""`
}) {
	cli, err := StarterNacos.NewConfigClient(StarterNacos.Settings{
		Servers: []string{nacosAddr},
		Timeout: 5 * time.Second,
	})
	if err != nil {
		smoke.Fail("create nacos config client failed: %v", err)
	}
	defer func() { _ = cli.Close() }()

	runPoolTest(ts.Pool, func(cfg PoolConfig) error { return publish(cli, cfg) })
}

// publish writes the pool.* properties to the Nacos data id through the SDK's
// gRPC publish path (POST /nacos/v1/cs/configs is gone in Nacos 3.2+).
func publish(cli *StarterNacos.ConfigClient, cfg PoolConfig) error {
	ok, err := cli.PublishConfig(log.RootFields(), vo.ConfigParam{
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
