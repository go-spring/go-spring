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
	"net/http"

	"go-spring.org/cloud/smoke"
	"go-spring.org/cloud/smoke/telemetry"
	_ "go-spring.org/starter-actuator"
	_ "go-spring.org/starter-otel"
)

// verifyObservability checks the actuator probes and Prometheus metrics.
// BigCache is an in-process cache: its observe step emits a per-op span, an
// access-log line and OTel metrics (bigcache_operation_total, etc.).
// actuatorAddr is the actuator's spring.actuator.addr.
func verifyObservability(actuatorAddr string) {
	smoke.Get("http://" + actuatorAddr + "/health").AssertStatus(http.StatusOK)
	smoke.Get("http://" + actuatorAddr + "/readyz").AssertStatus(http.StatusOK)
	fmt.Println("health: actuator probes UP on", actuatorAddr)

	if err := telemetry.AssertMetrics("http://"+actuatorAddr+"/metrics", "bigcache_operation_total"); err != nil {
		smoke.Fail("%v", err)
	}
	fmt.Println("observability: bigcache_operation_total exposed on http://" + actuatorAddr + "/metrics")
}
