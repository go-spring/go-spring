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

// Command consumer is a conformance probe: it resolves a service through the
// configured discovery backend and prints every endpoint it sees. It registers
// nothing, so the only way it can observe endpoints is through the platform's
// own registry (for example an instance registered by an external client).
package main

import (
	"context"
	"fmt"
	"os"
	"syscall"
	"time"

	"go-spring.org/cloud/discovery"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	_ "go-spring.org/starter-discovery-nacos"
	"go-spring.org/stdlib/goutil"
)

const serviceName = "orders"

type resolver struct {
	Backend discovery.Discovery `autowire:"main"`
}

func newResolver() *resolver { return &resolver{} }

func main() {
	// The smoke scripts run this binary from a working directory holding the
	// conf/app.properties they generated, so — unlike the examples — it keeps
	// the working directory gs.Run() loads from.
	r := gs.Provide(newResolver).As[gs.Rooter]()
	goutil.Go(log.RootFields(), func(ctx context.Context) {
		time.Sleep(500 * time.Millisecond)
		runTest(r.Interface().(*resolver))
	}, goutil.InheritCancel)
	gs.Run()
}

// runTest resolves serviceName until an endpoint shows up or the deadline
// passes. It exits the process itself: 0 through gs.Run's signal handler on
// success, 1 directly on failure, so the exit code is the probe's verdict.
func runTest(res *resolver) {
	ctx := log.RootFields()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		eps, err := res.Backend.Resolve(ctx, serviceName)
		if err == nil && len(eps) > 0 {
			for _, e := range eps {
				fmt.Printf("FOUND addr=%s weight=%d meta=%v\n", e.Addr, e.Weight, e.Metadata)
			}
			_ = syscall.Kill(os.Getpid(), syscall.SIGTERM)
			return
		}
		time.Sleep(300 * time.Millisecond)
	}
	fmt.Fprintln(os.Stderr, "NOT_FOUND")
	os.Exit(1)
}
