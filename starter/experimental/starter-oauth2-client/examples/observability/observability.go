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

// verifyObservability checks the actuator health probes and OTel signals:
// runtime metrics on :9370/metrics, stdout traces and access logs.
func verifyObservability() {
	smoke.Get("http://127.0.0.1:9370" + "/health").AssertStatus(http.StatusOK)
	smoke.Get("http://127.0.0.1:9370" + "/readyz").AssertStatus(http.StatusOK)
	fmt.Println("health: actuator probes UP on :9370")

	if err := telemetry.Verify("http://127.0.0.1:9370/metrics", "go_goroutine_count", "oauth2-client-observability"); err != nil {
		smoke.Fail("%v", err)
	}
}
