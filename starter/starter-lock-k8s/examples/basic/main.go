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
// The starter exports a lock.Locker under "${spring.lock.<name>}"; business code
// injects that interface and builds a lock.Election on top, exactly as it would
// with the etcd/consul/redis backends — switching backend is a blank-import swap.
//
// Leader election needs a real cluster, which cannot be provided locally, so the
// example is cluster-aware: when a kubeconfig (KUBECONFIG env) or in-cluster
// ServiceAccount is available it wires the Lease Locker and campaigns for
// leadership; otherwise it prints guidance and exits cleanly, so `go run .`
// never crashes outside a cluster. See deploy/ for an in-cluster run.
package main

import (
	"context"
	"fmt"
	"os"
	"syscall"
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

// ElectionDemo injects the Lease-backed Locker and runs a leader election on it.
// It is registered as a root object only when a cluster is reachable (see main).
type ElectionDemo struct {
	Locker lock.Locker `autowire:"default"`
}

func main() {
	kubeconfig := os.Getenv("KUBECONFIG")
	_, inClusterErr := rest.InClusterConfig()
	clusterAvailable := kubeconfig != "" || inClusterErr == nil

	if !clusterAvailable {
		log.Info(log.RootFields(), log.TagAppDef, "no cluster reachable (no KUBECONFIG, not in-cluster); showing wiring only. See deploy/ to run leader election in a cluster.")
		// The test returns at once: here the example only has to start, and
		// Main ends the process once it has.
		smoke.Run(func(context.Context) {},
			"No K8s cluster is reachable, so the application only shows its wiring. See deploy/ for an in-cluster run.")
		return
	}

	demo := &ElectionDemo{}
	// Configure declares one Lease-backed Locker named "default" (namespace
	// "default"; kubeconfig is only set when running out-of-cluster) and
	// registers the demo, which the container injects the Locker into.
	//
	// Run waits 500ms before it calls the test; the sleep keeps the election at
	// 800ms, where it was.
	smoke.Configure(func(app gs.App) {
		app.Property("spring.lock."+lockName+".backend", "k8s")
		app.Property("spring.lock."+lockName+".namespace", "default")
		if kubeconfig != "" {
			app.Property("spring.lock."+lockName+".kubeconfig", kubeconfig)
		}
		app.Provide(demo).As[gs.Rooter]()
	}).Run(func(context.Context) {
		time.Sleep(300 * time.Millisecond)
		demo.runElection()
	}, "Leader election over a Lease is active.")
}

// runElection campaigns for leadership, logs the outcome, and self-terminates
// once this instance becomes leader (or after a timeout), so the example is a
// one-shot.
func (d *ElectionDemo) runElection() {
	ctx := log.RootFields()
	if d.Locker == nil {
		log.Error(ctx, log.TagAppDef, fmt.Errorf("locker was not injected"), "locker was not injected")
		_ = syscall.Kill(os.Getpid(), syscall.SIGTERM)
		return
	}

	elected := make(chan struct{}, 1)
	e, err := lock.NewElection(lock.ElectionConfig{
		Locker:           d.Locker,
		Key:              leaderKey,
		OnStartedLeading: func(context.Context) { elected <- struct{}{} },
		RetryInterval:    500 * time.Millisecond,
	})
	if err != nil {
		log.Error(ctx, log.TagAppDef, err, "election config")
		return
	}

	runCtx, cancel := context.WithCancel(log.RootFields())
	go func() { _ = e.Run(runCtx) }()
	defer cancel()

	select {
	case <-elected:
		log.Info(ctx, log.TagAppDef, "became leader over Lease", log.String("leader_key", leaderKey), log.Any("is_leader", e.IsLeader()))
	case <-time.After(10 * time.Second):
		log.Warn(ctx, log.TagAppDef, "did not win leadership within timeout")
	}
	_ = syscall.Kill(os.Getpid(), syscall.SIGTERM)
}
