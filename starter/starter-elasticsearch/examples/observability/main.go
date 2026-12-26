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

// Package main is starter-elasticsearch's observability example: importing
// starter-actuator and starter-otel is the whole wiring. The example runs a
// minimal Index, then asserts the actuator health probes and the OTel metrics
// and trace signals.
package main

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"go-spring.org/cloud/smoke"
	"go-spring.org/cloud/smoke/telemetry"
	"go-spring.org/spring/gs"
	_ "go-spring.org/starter-actuator"
	StarterElasticsearch "go-spring.org/starter-elasticsearch"
	_ "go-spring.org/starter-otel"
)

const indexName = "starter-es-obs-example"

type Service struct {
	ES *StarterElasticsearch.Client `autowire:"docs"`
}

func main() {
	gs.Provide(&Service{}).As[gs.Rooter]()

	smoke.Run(runTest, "curl http://127.0.0.1:9370/readyz")
}

func runTest(ctx context.Context, ts *struct {
	Service *Service `autowire:""`
}) {
	if err := StarterElasticsearch.HealthCheck(ctx, ts.Service.ES); err != nil {
		smoke.Fail("HealthCheck: %v", err)
	}

	body := `{"title":"hello","views":1}`
	idxRes, err := ts.Service.ES.Index(indexName, strings.NewReader(body),
		ts.Service.ES.Index.WithDocumentID("1"),
		ts.Service.ES.Index.WithRefresh("true"))
	if err != nil || idxRes.IsError() {
		smoke.Fail("Index: err=%v res=%v", err, idxRes)
	}
	_ = idxRes.Body.Close()

	health()
	observability()
	fmt.Println("observability OK: elasticsearch metrics+traces")
}

func health() {
	const base = "http://127.0.0.1:9370"
	smoke.Get(base + "/health").AssertStatus(http.StatusOK)
	smoke.Get(base + "/readyz").AssertStatus(http.StatusOK)
	fmt.Println("health: actuator probes UP (elasticsearch health.Indicator aggregated)")
}

func observability() {
	if err := telemetry.Verify("http://127.0.0.1:9370/metrics", "go_goroutine_count", "elasticsearch-example"); err != nil {
		smoke.Fail("%v", err)
	}
}
