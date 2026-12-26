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
	"context"
	"fmt"

	"go-spring.org/cloud/smoke"
	"go-spring.org/spring/gs"

	// Blank-import registers the "apollo" config provider, consumable via
	// spring.config.import with live hot-reload.
	_ "go-spring.org/starter-config-apollo"
)

// Pool is the bean under test. It is registered as a root object so the
// container creates it eagerly and binds its gs.Dync[PoolConfig] field.
func main() {
	mockConfigService()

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
// publishing each config through the mock's store.
func runTest(ctx context.Context, ts *struct {
	Pool *Pool `autowire:""`
}) {
	runPoolTest(ts.Pool, func(cfg PoolConfig) error {
		store.set(cfg)
		return nil
	})
}
