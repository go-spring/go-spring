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

	"go-spring.org/cloud/smoke"
	"go-spring.org/cloud/smoke/telemetry"
	_ "go-spring.org/starter-actuator"
	_ "go-spring.org/starter-otel"
)

// verifyObservability checks the actuator probes and Prometheus metrics.
// BigCache is an in-process nanosecond cache: its OTel observer emits metrics
// (bigcache_operation_total, etc.) rather than per-op spans. actuatorAddr is
// the actuator's spring.actuator.addr.
func verifyObservability(actuatorAddr string) {
	for _, path := range []string{"/health", "/readyz"} {
		url := "http://" + actuatorAddr + path
		resp, err := http.Get(url)
		if err != nil {
			smoke.Fail("request %s: %v", url, err)
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			smoke.Fail("unexpected status for %s: got %d want 200", url, resp.StatusCode)
		}
	}
	fmt.Println("health: actuator probes UP on", actuatorAddr)

	if err := telemetry.AssertMetrics("http://"+actuatorAddr+"/metrics", "bigcache_operation_total"); err != nil {
		smoke.Fail("%v", err)
	}
	fmt.Println("observability: bigcache_operation_total exposed on http://" + actuatorAddr + "/metrics")
}
