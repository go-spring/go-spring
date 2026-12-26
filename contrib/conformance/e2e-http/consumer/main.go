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

// Command consumer is the other half of E2E-02: resolve a service through a
// real discovery backend, pick an endpoint with loadbalance, and make a real
// HTTP call to it.
package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"time"

	"go-spring.org/cloud/discovery"
	"go-spring.org/cloud/loadbalance"
	"go-spring.org/cloud/smoke"
	"go-spring.org/spring/gs"
	_ "go-spring.org/starter-discovery-nacos"
)

const serviceName = "e2e-orders"

type resolver struct {
	Backend discovery.Discovery `autowire:"main"`
}

func newResolver() *resolver { return &resolver{} }

func main() {
	gs.Provide(newResolver).As[gs.Rooter]()
	smoke.Run(runTest, "Resolves, picks, and calls a real HTTP backend.")
}

// runTest resolves serviceName, picks one of its endpoints with a round-robin
// balancer and calls it, retrying until a call succeeds or 30s pass.
func runTest(ctx context.Context, ts *struct {
	Backend discovery.Discovery `autowire:"main"`
}) {
	d := ts.Backend
	if d == nil {
		smoke.Fail("MISSING_BACKEND")
	}

	balancer := loadbalance.NewRoundRobin()
	smoke.Retry(func() error {
		eps, err := d.Resolve(context.Background(), serviceName)
		if err != nil {
			return err
		}
		if len(eps) == 0 {
			return fmt.Errorf("no endpoints for %s", serviceName)
		}
		ep, err := balancer.Pick(eps, loadbalance.PickInfo{})
		if err != nil {
			return err
		}
		body, err := get(ep.Addr)
		balancer.Complete(context.Background(), ep, err)
		if err != nil {
			return err
		}
		fmt.Printf("CALLED addr=%s body=%s\n", ep.Addr, body)
		return nil
	}, 30*time.Second, "resolve and call "+serviceName)
}

func get(addr string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+addr+"/greet", nil)
	if err != nil {
		return "", err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("status %d: %s", resp.StatusCode, body)
	}
	return string(body), nil
}
