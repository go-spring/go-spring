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

// Package main is starter-redigo's observability example: importing
// starter-actuator and starter-otel is the whole wiring. The example runs a
// minimal SET/GET, then asserts the actuator health probes and the OTel
// metrics and trace signals.
package main

import (
	"context"
	"fmt"
	"net/http"

	"github.com/gomodule/redigo/redis"
	gredis "go-spring.org/cloud/redis"
	"go-spring.org/cloud/smoke"
	"go-spring.org/cloud/smoke/telemetry"
	"go-spring.org/spring/gs"
	_ "go-spring.org/starter-actuator" // aggregates the redigo health.Indicator
	_ "go-spring.org/starter-otel"     // OTel providers on the process globals
	_ "go-spring.org/starter-redigo"   // the starter under example
)

type Service struct {
	Redis *gredis.Client `autowire:"cache"`
}

func main() {
	gs.Provide(&Service{}).As[gs.Rooter]()
	smoke.Run(runTest, "curl http://127.0.0.1:9370/readyz")
}

func runTest(ctx context.Context, ts *struct {
	Service *Service `autowire:""`
}) {
	c := ts.Service.Redis
	defer c.Close()
	if _, err := redis.String(c.NewCommand("SET", "obs-key", "obs-value").Result(ctx)); err != nil {
		smoke.Fail("SET: %v", err)
	}
	v, err := redis.String(c.NewCommand("GET", "obs-key").Result(ctx))
	if err != nil || v != "obs-value" {
		smoke.Fail("GET: got=%q err=%v", v, err)
	}
	// DBSIZE carries no statement detail, so its success emits at Info and the
	// run output carries the redigo access log line.
	if _, err := redis.Int(c.NewCommand("DBSIZE").Result(ctx)); err != nil {
		smoke.Fail("DBSIZE: %v", err)
	}

	health()
	observability()
	fmt.Println("observability OK: redigo metrics+traces")
}

// health proves the pool's health.Indicator is aggregated by the actuator.
func health() {
	const base = "http://127.0.0.1:9370"
	smoke.Get(base + "/readyz").AssertStatus(http.StatusOK)
	smoke.Get(base + "/health").AssertStatus(http.StatusOK)
	fmt.Println("health: actuator probes UP (redigo health.Indicator aggregated)")
}

// observability proves the OTel providers are live: /metrics on the actuator
// exposes the Go runtime metrics; traces go to stdout and the access log line
// to the normal log output.
func observability() {
	if err := telemetry.Verify("http://127.0.0.1:9370/metrics", "go_goroutine_count", "redigo-example"); err != nil {
		smoke.Fail("%v", err)
	}
}
