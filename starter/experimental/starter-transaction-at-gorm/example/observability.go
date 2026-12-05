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

// verifyObservability checks the actuator health probes and OTel signals:
// runtime metrics on :9370/metrics in every profile, plus Jaeger traces when
// GS_SPRING_PROFILES_ACTIVE=otel is set.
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

	if err := otelsmoke.Verify("http://127.0.0.1:9370/metrics", "go_goroutine_count", "transaction-at-gorm-example"); err != nil {
		fmt.Fprintln(os.Stderr, "FAIL:", err)
		os.Exit(1)
	}
}
