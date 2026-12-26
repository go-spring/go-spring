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

// Command multi-backend resolves the same service through two named discovery
// backends in one process and prints each result independently. It shows that
// backends coexist and that one failing backend does not decide for the other.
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
	Nacos  discovery.Discovery `autowire:"nacos"`
	Consul discovery.Discovery `autowire:"consul"`
}

func newResolver() *resolver { return &resolver{} }

func main() {
	gs.Provide(newResolver).As[gs.Rooter]()
	smoke.Run(runTest, "Resolves the same service through two named backends.")
}

// runTest resolves serviceName through each backend and prints each result.
func runTest(ctx context.Context, ts *struct {
	Nacos  discovery.Discovery `autowire:"nacos"`
	Consul discovery.Discovery `autowire:"consul"`
}) {
	resolve("nacos", ts.Nacos)
	resolve("consul", ts.Consul)
}

func resolve(name string, d discovery.Discovery) {
	if d == nil {
		fmt.Printf("%s MISSING_BACKEND\n", name)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	eps, err := d.Resolve(ctx, serviceName)
	if err != nil {
		fmt.Printf("%s ERR %v\n", name, err)
		return
	}
	for _, e := range eps {
		fmt.Printf("%s FOUND addr=%s weight=%d meta=%v\n", name, e.Addr, e.Weight, e.Metadata)
	}
	if len(eps) == 0 {
		fmt.Printf("%s EMPTY\n", name)
	}
}
