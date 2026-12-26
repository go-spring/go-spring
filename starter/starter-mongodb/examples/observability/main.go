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

// Package main is starter-mongodb's observability example: importing
// starter-actuator and starter-otel is the whole wiring. The example runs a
// minimal write/read against MongoDB, then asserts the actuator health probes
// and the OTel metrics and trace signals.
package main

import (
	"context"
	"fmt"
	"net/http"

	"go-spring.org/cloud/smoke"
	"go-spring.org/cloud/smoke/telemetry"
	"go-spring.org/spring/gs"
	_ "go-spring.org/starter-actuator"
	StarterMongoDB "go-spring.org/starter-mongodb"
	_ "go-spring.org/starter-otel"
	"go.mongodb.org/mongo-driver/v2/bson"
)

type Service struct {
	Mongo *StarterMongoDB.Client `autowire:"a"`
}

func main() {
	gs.Provide(&Service{}).As[gs.Rooter]()

	smoke.Run(runTest, "curl http://127.0.0.1:9370/readyz")
}

func runTest(ctx context.Context, ts *struct {
	Service *Service `autowire:""`
}) {
	coll := ts.Service.Mongo.Database("obs").Collection("kv")
	if err := coll.Drop(ctx); err != nil {
		smoke.Fail("DROP: %v", err)
	}
	if _, err := coll.InsertOne(ctx, bson.M{"key": "key", "value": "hello"}); err != nil {
		smoke.Fail("InsertOne: %v", err)
	}
	var res bson.M
	sr, err := coll.FindOne(ctx, bson.M{"key": "key"})
	if err == nil {
		err = sr.Decode(&res)
	}
	if err != nil || fmt.Sprint(res["value"]) != "hello" {
		smoke.Fail("FindOne: val=%v err=%v", res["value"], err)
	}
	// ListDatabaseNames carries no namespace detail, so its success emits at
	// Info and the run output carries the mongodb access log line.
	if _, err := ts.Service.Mongo.ListDatabaseNames(ctx, bson.M{}); err != nil {
		smoke.Fail("ListDatabaseNames: %v", err)
	}

	health()
	observability()
	fmt.Println("observability OK: mongodb metrics+traces")
}

func health() {
	const base = "http://127.0.0.1:9370"
	smoke.Get(base + "/health").AssertStatus(http.StatusOK)
	smoke.Get(base + "/readyz").AssertStatus(http.StatusOK)
	fmt.Println("health: actuator probes UP (mongodb health.Indicator aggregated)")
}

func observability() {
	if err := telemetry.Verify("http://127.0.0.1:9370/metrics", "go_goroutine_count", "mongodb-example"); err != nil {
		smoke.Fail("%v", err)
	}
}
