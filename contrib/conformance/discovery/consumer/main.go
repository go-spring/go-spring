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
	"time"

	"go-spring.org/cloud/discovery"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/smoke"
	_ "go-spring.org/starter-discovery-nacos"
)

const serviceName = "orders"

type resolver struct {
	Backend discovery.Discovery `autowire:"main"`
}

func newResolver() *resolver { return &resolver{} }

func main() {
	r := gs.Provide(newResolver).As[gs.Rooter]()
	smoke.Main(func() {
		time.Sleep(500 * time.Millisecond)
		ctx := context.Background()
		backend := r.Interface().(*resolver).Backend
		if backend == nil {
			fmt.Fprintln(os.Stderr, "MISSING_BACKEND")
			os.Exit(1)
		}
		deadline := time.Now().Add(20 * time.Second)
		for time.Now().Before(deadline) {
			eps, err := backend.Resolve(ctx, serviceName)
			if err == nil && len(eps) > 0 {
				for _, e := range eps {
					fmt.Printf("FOUND addr=%s weight=%d meta=%v\n", e.Addr, e.Weight, e.Metadata)
				}
				return
			}
			time.Sleep(300 * time.Millisecond)
		}
		fmt.Fprintln(os.Stderr, "NOT_FOUND")
		os.Exit(1)
	}, "Keeps resolving until it finds an endpoint.")
}
