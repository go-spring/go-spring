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

// Command example demonstrates wiring starter-lock-k8s into a Go-Spring
// application to run leader election over a coordination.k8s.io/Lease, with no
// external middleware.
//
// The starter exports a lock.Locker under "${spring.lock.<name>}"; the
// application builds a lock.ElectionRunner over that interface as a
// container-managed bean, exactly as it would with the etcd/consul/redis
// backends — switching backend is a blank-import swap.
//
// Leader election needs a real cluster, which cannot be provided locally, so the
// example is cluster-aware: when a kubeconfig (KUBECONFIG env) or in-cluster
// ServiceAccount is available it wires the Lease Locker and campaigns for
// leadership; otherwise it prints guidance and exits cleanly, so `go run .`
// never crashes outside a cluster. See deploy/ for an in-cluster run.
package main

import (
	"context"
	"os"
	"time"

	"go-spring.org/cloud/lock"
	"go-spring.org/cloud/smoke"
	"go-spring.org/log"
	"go-spring.org/spring/gs"

	// Blank-import registers the Lease-backed Locker beans declared under
	// spring.lock.
	_ "go-spring.org/starter-lock-k8s"
	"k8s.io/client-go/rest"
)

// lockName matches the map key set under spring.lock.<lockName> below; leaderKey
// is the Lease name candidates contend for.
const (
	lockName  = "default"
	leaderKey = "example-leader"
)

func main() {
	kubeconfig := os.Getenv("KUBECONFIG")
	_, inClusterErr := rest.InClusterConfig()
	clusterAvailable := kubeconfig != "" || inClusterErr == nil

	if !clusterAvailable {
		log.Info(log.RootFields(), log.TagAppDef, "no cluster reachable (no KUBECONFIG, not in-cluster); showing wiring only. See deploy/ to run leader election in a cluster.")
		// The test returns at once: here the example only has to start, and
		// Main ends the process once it has.
		smoke.Run(func(context.Context) {})
		return
	}

	elected := make(chan struct{}, 1)
	// Configure declares one Lease-backed Locker named "default" (namespace
	// "default"; kubeconfig is only set when running out-of-cluster) and the
	// ElectionRunner bean over it: the Runner starts the campaign during
	// startup and the destroy hook waits for the lock to be released on
	// shutdown.
	smoke.Configure(func(app gs.App) {
		app.Property("spring.lock."+lockName+".backend", "k8s")
		app.Property("spring.lock."+lockName+".namespace", "default")
		if kubeconfig != "" {
			app.Property("spring.lock."+lockName+".kubeconfig", kubeconfig)
		}
		app.Provide(func(l lock.Locker) (*lock.ElectionRunner, error) {
			return lock.NewElectionRunner(lock.ElectionConfig{
				Locker:           l,
				Key:              leaderKey,
				RetryInterval:    500 * time.Millisecond,
				OnStartedLeading: func(context.Context) { elected <- struct{}{} },
			})
		}).As[gs.Runner]().Destroy((*lock.ElectionRunner).Stop)
	}).Run(func(ctx context.Context) {
		select {
		case <-elected:
			log.Info(ctx, log.TagAppDef, "became leader over Lease", log.String("leader_key", leaderKey))
		case <-time.After(10 * time.Second):
			log.Warn(ctx, log.TagAppDef, "did not win leadership within timeout")
		}
	})
}
