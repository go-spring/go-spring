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

// Command consumer-both is the portability probe: the SAME binary imports both
// discovery backends and resolves the configured service. Only the config
// directory (and therefore spring.discovery.main.backend) changes between runs.
package main

import (
	"context"
	"fmt"
	"time"

	"go-spring.org/cloud/discovery"
	"go-spring.org/cloud/smoke"
	"go-spring.org/spring/gs"
	_ "go-spring.org/starter-discovery-consul"
	_ "go-spring.org/starter-discovery-nacos"
)

const serviceName = "orders"

type resolver struct {
	Backend discovery.Discovery `autowire:"main"`
}

func newResolver() *resolver { return &resolver{} }

func main() {
	gs.Provide(newResolver).As[gs.Rooter]()
	smoke.Run(runTest, "Keeps resolving until it finds an endpoint.")
}

// runTest polls the backend until it returns an endpoint for serviceName,
// prints what it found, and fails if none shows up within 20s.
func runTest(ctx context.Context, ts *struct {
	Backend discovery.Discovery `autowire:"main"`
}) {

	backend := ts.Backend
	if backend == nil {
		smoke.Fail("MISSING_BACKEND")
	}
	smoke.Retry(func() error {
		eps, err := backend.Resolve(ctx, serviceName)
		if err != nil {
			return fmt.Errorf("NOT_FOUND: %w", err)
		}
		if len(eps) == 0 {
			return fmt.Errorf("NOT_FOUND")
		}
		for _, e := range eps {
			fmt.Printf("FOUND addr=%s weight=%d meta=%v\n", e.Addr, e.Weight, e.Metadata)
		}
		return nil
	}, 20*time.Second, "resolve "+serviceName)
}
