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

// Command example is a self-contained smoke test for the FUSED path: sentinel
// is selected as a rate-limit algorithm inside the resilience engine, so the
// same pipeline (matching, timeout, retry, metrics) runs with sentinel's flow
// control in the limiter slot.
//
// The container wires the path: the ratelimit package contributes the shared
// Factory, starter-governance-sentinel contributes its Provider bean, and the
// resilience package contributes its Manager over the collected providers. The
// example only injects the Manager and applies a rate-limit rule.
//
// It asserts its expectations and exits non-zero on failure, so no external
// services (or docker) are required.
package main

import (
	"context"
	"fmt"
	"net"
	"net/http"

	"go-spring.org/cloud/governance/capability/matcher"
	"go-spring.org/cloud/governance/capability/ratelimit"
	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
	"go-spring.org/cloud/smoke"
	"go-spring.org/cloud/traffic"
	StarterGovernanceSentinel "go-spring.org/starter-governance-sentinel"
	"go-spring.org/stdlib/goutil"
)

func main() {
	smoke.Run(runTest)
}

// runTest proves the fusion: a resilience policy naming the sentinel limiter
// algorithm gets its admission decision from sentinel, while the call still
// runs through the framework's engine (so timeout, retry and the neutral
// ErrRateLimited are the engine's).
func runTest(ctx context.Context, ts *struct {
	Manager *resilience.Manager `autowire:""`
}) {
	mgr := ts.Manager
	if err := mgr.ApplyRateLimit(resilience.RateLimitSettings{Services: []resilience.RateLimitService{{
		Service: "sentinel:example",
		Rules: []resilience.RateLimitRule{{
			ActionMatch: matcher.ActionMatch{Exact: matcher.ServiceScopeAction},
			Policy: ratelimit.Policy{
				Limiter:   StarterGovernanceSentinel.LimiterAlgorithm,
				RateLimit: 2, // two units per second
			},
		}},
	}}}); err != nil {
		smoke.Fail("apply rate-limit rules: %v", err)
	}
	exec := mgr.Wrap("sentinel:example", nil, resilience.TimeoutRetry{})

	srv := &http.Server{}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		smoke.Fail("listen: %v", err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/ping", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok"))
	})
	srv.Handler = mux
	goutil.Go(ctx, func(ctx context.Context) { _ = srv.Serve(ln) }, goutil.InheritCancel)
	defer func() { _ = srv.Close() }()

	prop := traffic.NewDefaultPropagator(traffic.DefaultBinding())
	client := &http.Client{Transport: resilience.NewRoundTripper(
		http.DefaultTransport, exec, "sentinel:example", prop, nil)}

	var admitted, limited int
	for range 3 {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+ln.Addr().String()+"/ping", nil)
		if err != nil {
			smoke.Fail("build request: %v", err)
		}
		resp, err := client.Do(req)
		if err != nil {
			limited++
			continue
		}
		admitted++
		_ = resp.Body.Close()
	}
	if admitted != 2 || limited != 1 {
		smoke.Fail("sentinel flow: got %d admitted / %d limited, want 2 / 1", admitted, limited)
	}
	fmt.Printf("sentinel limiter: %d admitted, %d rate-limited (budget 2/s)\n", admitted, limited)
}
