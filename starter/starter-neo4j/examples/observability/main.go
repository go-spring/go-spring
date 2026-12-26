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

// Package main is starter-neo4j's observability example: importing
// starter-actuator and starter-otel is the whole wiring. The example runs one
// Cypher round-trip, then asserts the actuator health probes and the OTel
// metrics and trace signals.
package main

import (
	"context"
	"fmt"
	"net/http"

	"github.com/neo4j/neo4j-go-driver/v5/neo4j"
	"go-spring.org/cloud/smoke"
	"go-spring.org/cloud/smoke/telemetry"
	"go-spring.org/spring/gs"
	_ "go-spring.org/starter-actuator"
	StarterNeo4j "go-spring.org/starter-neo4j"
	_ "go-spring.org/starter-otel"
)

type Service struct {
	Neo4j *StarterNeo4j.Client `autowire:"graph"`
}

func main() {
	gs.Provide(&Service{}).As[gs.Rooter]()

	smoke.Run(runTest, "curl http://127.0.0.1:9370/readyz")
}

func runTest(ctx context.Context, ts *struct {
	Service *Service `autowire:""`
}) {
	if err := StarterNeo4j.HealthCheck(ctx, ts.Service.Neo4j); err != nil {
		smoke.Fail("HealthCheck: %v", err)
	}
	// VerifyConnectivity carries no Cypher text, so its success emits at Info
	// and the run output carries the neo4j access log line.
	if err := ts.Service.Neo4j.VerifyConnectivity(ctx); err != nil {
		smoke.Fail("VerifyConnectivity: %v", err)
	}
	res, err := StarterNeo4j.ExecuteQuery(ctx, ts.Service.Neo4j, "RETURN 1 AS ok", nil, neo4j.EagerResultTransformer)
	if err != nil || len(res.Records) == 0 {
		smoke.Fail("query: err=%v", err)
	}
	if ok, _ := res.Records[0].Get("ok"); ok != int64(1) {
		smoke.Fail("query expected 1, got %v", ok)
	}

	health()
	observability()
	fmt.Println("observability OK: neo4j metrics+traces")
}

func health() {
	const base = "http://127.0.0.1:9370"
	smoke.Get(base + "/health").AssertStatus(http.StatusOK)
	smoke.Get(base + "/readyz").AssertStatus(http.StatusOK)
	fmt.Println("health: actuator probes UP (neo4j health.Indicator aggregated)")
}

func observability() {
	if err := telemetry.Verify("http://127.0.0.1:9370/metrics", "go_goroutine_count", "neo4j-example"); err != nil {
		smoke.Fail("%v", err)
	}
}
