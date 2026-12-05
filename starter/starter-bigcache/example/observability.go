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

package main

import (
	"fmt"
	"io"
	"net/http"
	"os"

	_ "go-spring.org/starter-actuator"
	_ "go-spring.org/starter-otel"
	otelsmoke "go-spring.org/starter-otel/smoke"
)

// verifyObservability checks the actuator probes and Prometheus metrics.
// BigCache is an in-process nanosecond cache: its OTel observer emits metrics
// (bigcache_operation_total, etc.) rather than per-op spans.
func verifyObservability() {
	for _, path := range []string{"/health", "/readyz"} {
		url := "http://127.0.0.1:9370" + path
		resp, err := http.Get(url)
		if err != nil {
			fmt.Fprintf(os.Stderr, "FAIL: request %s: %v\n", url, err)
			os.Exit(1)
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			fmt.Fprintf(os.Stderr, "FAIL: unexpected status for %s: got %d want 200\n", url, resp.StatusCode)
			os.Exit(1)
		}
	}
	fmt.Println("health: actuator probes UP on :9370")

	if err := otelsmoke.AssertMetrics("http://127.0.0.1:9370/metrics", "bigcache_operation_total"); err != nil {
		fmt.Fprintln(os.Stderr, "FAIL:", err)
		os.Exit(1)
	}
	fmt.Println("observability: bigcache_operation_total exposed on http://127.0.0.1:9370/metrics")
}
