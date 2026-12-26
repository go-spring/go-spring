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

// Command example wires starter-discovery-consul into a Go-Spring application:
// blank-importing the starter plus a spring.discovery.main.backend=consul entry
// creates the backend bean "main"; ${spring.registration.service-name} then
// registers this instance into Consul once the app is ready and deregisters it
// on shutdown (through the discovery registration core), while the same bean serves
// as the consumer-side discovery backend, which the
// verify loop uses to resolve this process's own registration back — proving
// the register→discover loop end to end on one config entry.
//
// It needs a reachable Consul agent at the configured address; check.sh starts
// one in Docker.
package main

import (
	"context"
	"fmt"
	"time"

	"go-spring.org/cloud/discovery"
	"go-spring.org/cloud/smoke"
	"go-spring.org/log"
	"go-spring.org/spring/gs"

	// Blank-import registers the Consul registry, the register-on-ready
	// server, and the discovery backend derived from the center config.
	_ "go-spring.org/starter-discovery-consul"
)

func main() {
	gs.Provide(NewVerifyRunner).As[gs.Rooter]()
	smoke.Run(runTest, "Follow the README commands in another terminal.")
}

// VerifyRunner resolves this process's own registration back through the
// discovery backend derived from the ${spring.discovery.main} entry.
type VerifyRunner struct {
	// backend is the backend bean named "main" — the entry it was
	// configured from.
	backend discovery.Discovery `autowire:"main"`
}

// NewVerifyRunner builds the verify runner.
func NewVerifyRunner() *VerifyRunner { return &VerifyRunner{} }

// runTest is given the verify runner; it polls the discovery backend until
// the discovery server (which registers on app readiness) has published this
// instance, prints what it found, then stops the app so the example
// self-terminates.
func runTest(ctx context.Context, ts *struct {
	Runner *VerifyRunner `autowire:""`
}) {
	v := ts.Runner
	d := v.backend
	if d == nil {
		log.Error(ctx, log.TagAppDef, fmt.Errorf("discovery backend %q not wired", "main"), "discovery backend", log.String("value", "main"))
		return
	}
	var eps []discovery.Endpoint
	smoke.Retry(func() error {
		var err error
		if eps, err = d.Resolve(ctx, "orders"); err != nil {
			return err
		}
		if len(eps) == 0 {
			return fmt.Errorf("service orders has no instances yet")
		}
		return nil
	}, 30*time.Second, "resolve orders")
	for _, e := range eps {
		fmt.Printf("discovered endpoint=%s weight=%d metadata=%v\n", e.Addr, e.Weight, e.Metadata)
	}
	// One-shot: stop the app so the example terminates (and deregisters).
}
