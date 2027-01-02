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
//  3. By default the import reads a ConfigMap from the mock Kubernetes API this
//     example starts locally (conf/kubeconfig); in a cluster set
//     K8S_KUBECONFIG to empty to use the ServiceAccount instead. The ConfigMap
//     is read at startup and watched by an informer, so an edit triggers a
//     property refresh and the pool's bound field updates without a restart;
//     connections dialed under an older config are retired on their next use.
package main

import (
	"context"
	"fmt"
	"os"

	"go-spring.org/cloud/smoke"
	"go-spring.org/log"
	"go-spring.org/spring/gs"

	// Blank-import registers the "k8s" config provider, consumable via
	// spring.config.import with live hot-reload.
	_ "go-spring.org/starter-config-k8s"
)

func main() {
	// Start the mock API unless the import points at a real cluster (a
	// non-default K8S_KUBECONFIG) or at the in-cluster ServiceAccount (empty).
	if v, ok := os.LookupEnv("K8S_KUBECONFIG"); !ok || v == "conf/kubeconfig" {
		startMockK8sAPI()
	}

	pool := &Pool{}
	// Print on every change so a manual run (-manual) can watch the hot-reload
	// happen; the self-test reads the field directly.
	pool.Cfg.OnChanged(func(ctx context.Context, newVal, oldVal PoolConfig) {
		fmt.Printf("pool config: %+v -> %+v\n", oldVal, newVal)
	})
	// Register Pool as a root object so the container creates it eagerly and
	// binds its gs.Dync[PoolConfig] field.
	gs.Provide(pool).As[gs.Rooter]()

	smoke.Run(runTest)
}

// runTest dials a connection under whatever config is bound and self-terminates.
// The pool config comes from the mock (or real) ConfigMap; a subsequent
// `kubectl edit configmap app-config` would hot-reload it (the next Get then
// retires connections dialed under the old config, see pool.go).
func runTest(ctx context.Context, ts *struct {
	Pool *Pool `autowire:""`
}) {
	p := ts.Pool

	cfg := p.Cfg.Value()
	fmt.Printf("pool config: %+v\n", cfg)
	log.Info(ctx, log.TagAppDef, "config-k8s example wired",
		log.Int("pool.max-idle", cfg.MaxIdle),
		log.String("pool.max-conn-age", cfg.MaxConnAge.String()))

	// A connection is stamped with the config it was dialed under and is
	// reused while neither too old nor stale.
	c := p.Get()
	p.Put(c)
	if again := p.Get(); again != c {
		smoke.Fail("conn #%d should be reused, got #%d", c.ID, again.ID)
	}
	fmt.Printf("conn #%d dialed with %+v and reused\n", c.ID, c.Cfg)
	p.Put(c)
	fmt.Println("pool self-test passed")
}
