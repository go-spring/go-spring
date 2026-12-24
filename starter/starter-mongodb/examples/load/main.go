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
// breakdown. Every command is a governed call (see the starter's run.go); the
// timeout/retry and breaker rules in conf/*.properties apply per command and
// hot-reload while the loop runs — edit them to "set fire" and watch.
package main

import (
	"context"
	"flag"
	"os"
	"time"

	"go-spring.org/cloud/experimental/loadtest"
	"go-spring.org/log"

	// The two control-plane roots consume the file sources wired in source.go;
	// a root is linked in by whoever feeds it, nothing aggregates it.
	_ "go-spring.org/cloud/governance/controlplane/circuitbreaker"
	_ "go-spring.org/cloud/governance/controlplane/timeoutretry"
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
	bean := gs.Provide(&Service{}).As[gs.Rooter]()
	smoke.Main(func() {
		time.Sleep(500 * time.Millisecond) // let gs wire + the client dial + ping
		runLoad(bean.Interface().(*Service))
	}, "the load runs once on startup; -concurrency and -duration set its shape.")
}

func runLoad(s *Service) {
	ctx := log.RootFields()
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
	loadtest.Run(ctx, loadtest.Config{Concurrency: *concurrency, Duration: *duration}, op).Print(os.Stdout)
}
