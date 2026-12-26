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

// Command example wires starter-discovery-zookeeper into a Go-Spring
// application: blank-importing the starter plus a
// spring.discovery.main.backend=zookeeper entry creates the backend bean
// "main"; ${spring.registration.service-name} then registers this
// instance into the ensemble once the app is ready and deregisters it on
// shutdown (through the discovery registration core), while the same bean serves as
// the consumer-side discovery backend cited by its name.
//
// To make the mechanism visible without an external client, a goroutine resolves
// the just-registered instance back through the discovery backend, prints what
// it found, then SIGTERMs the app so the example self-terminates (exercising
// the deregister-on-shutdown path). It needs a reachable ZooKeeper at the
// configured address; check.sh starts one in Docker.
package main

import (
	"context"
	"fmt"
	"time"

	"go-spring.org/cloud/discovery"
	"go-spring.org/cloud/smoke"
	"go-spring.org/log"
	"go-spring.org/spring/gs"

	// Blank-import registers the center module: the shared connection, the
	// register-on-ready server, and the derived discovery backend.
	_ "go-spring.org/starter-discovery-zookeeper"
)

// serviceName matches ${spring.registration.service-name} in conf/app.properties.
const serviceName = "orders"

func main() {
	gs.Provide(NewVerifyRunner).As[gs.Rooter]()
	smoke.Run(runTest, "Follow the README commands in another terminal.")
}

// VerifyRunner resolves this process's own registration back through the
// zookeeper discovery backend "main", proving the register→discover
// loop end to end.
type VerifyRunner struct {
	// backend is the backend bean named "main" — the named entry it
	// was configured from.
	backend discovery.Discovery `autowire:"main"`
}

// NewVerifyRunner builds the verify runner.
func NewVerifyRunner() *VerifyRunner { return &VerifyRunner{} }

// runTest polls the discovery backend until this instance (which registers
// on app readiness) is published — 30s at most, then the run fails — and
// prints what it found; returning stops the app so the example
// self-terminates.
func runTest(ctx context.Context, ts *struct {
	Backend discovery.Discovery `autowire:"main"`
}) {
	d := ts.Backend
	if d == nil {
		log.Error(ctx, log.TagAppDef, fmt.Errorf("discovery backend %q not wired", "main"), "discovery backend", log.String("value", "main"))
		return
	}
	var eps []discovery.Endpoint
	smoke.Retry(func() error {
		var err error
		if eps, err = d.Resolve(ctx, serviceName); err != nil {
			return err
		}
		if len(eps) == 0 {
			return fmt.Errorf("service %s has no instances yet", serviceName)
		}
		return nil
	}, 30*time.Second, "resolve "+serviceName)
	for _, e := range eps {
		fmt.Printf("discovered endpoint=%s weight=%d metadata=%v\n", e.Addr, e.Weight, e.Metadata)
	}
	// One-shot: stop the app so the example terminates (and deregisters).
}
