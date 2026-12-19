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
	"os"
	"time"

	"go-spring.org/cloud/discovery"
	"go-spring.org/cloud/loadbalance"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/smoke"
	_ "go-spring.org/starter-discovery-nacos"
)

const serviceName = "e2e-orders"

type resolver struct {
	Backend discovery.Discovery `autowire:"main"`
}

func newResolver() *resolver { return &resolver{} }

func main() {
	r := gs.Provide(newResolver).As[gs.Rooter]()
	smoke.Main(func() {
		time.Sleep(500 * time.Millisecond)
		d := r.Interface().(*resolver).Backend
		if d == nil {
			fmt.Fprintln(os.Stderr, "MISSING_BACKEND")
			os.Exit(1)
		}

		balancer := loadbalance.NewRoundRobin()
		deadline := time.Now().Add(30 * time.Second)
		var lastErr error
		for time.Now().Before(deadline) {
			eps, err := d.Resolve(context.Background(), serviceName)
			if err != nil || len(eps) == 0 {
				lastErr = err
				time.Sleep(500 * time.Millisecond)
				continue
			}
			ep, err := balancer.Pick(eps, loadbalance.PickInfo{})
			if err != nil {
				lastErr = err
				time.Sleep(500 * time.Millisecond)
				continue
			}
			body, err := get(ep.Addr)
			balancer.Complete(context.Background(), ep, err)
			if err != nil {
				lastErr = err
				time.Sleep(500 * time.Millisecond)
				continue
			}
			fmt.Printf("CALLED addr=%s body=%s\n", ep.Addr, body)
			return
		}
		fmt.Fprintf(os.Stderr, "E2E FAILED: %v\n", lastErr)
		os.Exit(1)
	}, "Resolves, picks, and calls a real HTTP backend.")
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
