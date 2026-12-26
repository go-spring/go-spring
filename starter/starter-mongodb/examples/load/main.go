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

// Package main is the load-test binary for starter-mongodb. It wires a MongoDB
// client and drives an upsert + findOne round-trip through the shared
// [loadtest] harness, printing throughput / latency percentiles / error
// breakdown.
package main

import (
	"context"
	"flag"
	"os"
	"time"

	"go-spring.org/cloud/experimental/loadtest"
	"go-spring.org/cloud/smoke"
	"go-spring.org/spring/gs"
	StarterMongoDB "go-spring.org/starter-mongodb"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// Service is the root bean holding the autowired client instance "load".
type Service struct {
	Mongo *StarterMongoDB.Client `autowire:"load"`
}

var (
	concurrency = flag.Int("concurrency", 16, "concurrent workers")
	duration    = flag.Duration("duration", 5*time.Second, "load duration")
)

func main() {
	gs.Provide(&Service{}).As[gs.Rooter]()
	smoke.Run(runTest, "the load runs once on startup; -concurrency and -duration set its shape.")
}

func runTest(ctx context.Context, ts *struct {
	Svc *Service `autowire:""`
}) {
	s := ts.Svc
	coll := s.Mongo.Database("load").Collection("kv")
	filter := bson.M{"_id": "load"}
	op := func(ctx context.Context) error {
		if _, err := coll.UpdateOne(ctx, filter, bson.M{"$set": bson.M{"v": "v"}},
			options.UpdateOne().SetUpsert(true)); err != nil {
			return err
		}
		sr, err := coll.FindOne(ctx, filter)
		if err != nil {
			return err
		}
		var res bson.M
		return sr.Decode(&res)
	}
	res := loadtest.New().
		Driver(loadtest.ClosedLoop{Concurrency: *concurrency}).
		Duration(*duration).
		Assert("zero-errors", loadtest.AssertErrorRateBelow(0.02)).
		Run(ctx, op)
	res.Print(os.Stdout)
	if !res.Passed() {
		smoke.Fail("load run failed its assertions")
	}
}
