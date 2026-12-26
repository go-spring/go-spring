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

// Package main is starter-http-client's discovery example: the generated client
// routes by service name through a static discovery backend and load-balances
// across two in-process instances (observed via servedBy flipping).
package main

import (
	"context"
	"fmt"
	"net/http"

	"go-spring.org/cloud/discovery"
	"go-spring.org/cloud/smoke"
	"go-spring.org/spring/gs"
	_ "go-spring.org/starter-http-client"
	"go-spring.org/starter-http-client/examples/basic/proto"
)

const (
	addrBackendA = "127.0.0.1:9481"
	addrBackendB = "127.0.0.1:9482"
	serviceName  = "greet-svc"
)

func main() {
	gs.Provide(func() (discovery.Discovery, error) {
		return discovery.NewStaticDiscovery(
			discovery.Endpoint{Addr: addrBackendA, Healthy: true},
			discovery.Endpoint{Addr: addrBackendB, Healthy: true},
		), nil
	}).Name("static")

	go startBackend(addrBackendA, "backend-A")
	go startBackend(addrBackendB, "backend-B")

	smoke.Run(runTest, "the discovery + load-balancing smoke runs once on startup and exits.")
}

func startBackend(addr, servedBy string) {
	mux := http.NewServeMux()
	mux.HandleFunc("/greet", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w,
			`{"message":"Hello, %s!","servedBy":%q,"traceParent":""}`,
			r.URL.Query().Get("name"), servedBy)
	})
	_ = http.ListenAndServe(addr, mux)
}

func runTest(ctx context.Context) {
	client := &proto.Client{Target: serviceName}
	seen := map[string]int{}
	for range 4 {
		_, out, err := client.Greet(ctx, &proto.GreetReq{Name: "Grace"})
		if err != nil {
			smoke.Fail("discovered call failed: %v", err)
		}
		seen[out.ServedBy]++
	}
	if seen["backend-A"] == 0 || seen["backend-B"] == 0 {
		smoke.Fail("load balancing did not spread across instances: %v", seen)
	}
	fmt.Printf("discovery+LB OK: round-robin hit %v\n", seen)
}
