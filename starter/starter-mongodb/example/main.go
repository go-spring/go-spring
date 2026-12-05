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

// Command example is starter-mongodb's example: CRUD operations, plus
// discovery, outbound rate-limit governance, actuator health probes, and OTel
// always on with "otel" profile export to Jaeger.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	"go-spring.org/spring/gs"
	_ "go-spring.org/starter-actuator"
	StarterMongoDB "go-spring.org/starter-mongodb"
	_ "go-spring.org/starter-otel"
	otelsmoke "go-spring.org/starter-otel/smoke"
	"go.mongodb.org/mongo-driver/v2/bson"
)

type Service struct {
	Mongo     *StarterMongoDB.Client `autowire:"a"`
	DiscMongo *StarterMongoDB.Client `autowire:"disc"`
}

func (s *Service) coll() *StarterMongoDB.Collection {
	return s.Mongo.Database("test").Collection("kv")
}

func main() {
	svrBean := gs.Provide(&Service{}).Export(gs.As[gs.Rooter]())

	gs.RunSmoke(func() {
		time.Sleep(500 * time.Millisecond)
		runTest(svrBean.Interface().(*Service))
	}, "curl http://127.0.0.1:9370/readyz")
}

func runTest(s *Service) {
	mongoCRUD(s)
	discoveryAndGovernance(s.DiscMongo)
	health()
	observability()
}

func mongoCRUD(s *Service) {
	ctx := context.Background()
	if err := StarterMongoDB.HealthCheck(ctx, s.Mongo); err != nil {
		fail("HealthCheck: %v", err)
	}
	if err := s.coll().Drop(ctx); err != nil {
		fail("DROP: %v", err)
	}

	insertRes, err := s.coll().InsertOne(ctx, bson.M{"key": "key", "value": "value"})
	if err != nil || insertRes == nil || insertRes.InsertedID == nil {
		fail("InsertOne: err=%v res=%v", err, insertRes)
	}

	var res bson.M
	sr, err := s.coll().FindOne(ctx, bson.M{"key": "key"})
	if err == nil {
		err = sr.Decode(&res)
	}
	if err != nil || fmt.Sprint(res["value"]) != "value" {
		fail("FindOne: val=%v err=%v", res["value"], err)
	}

	updateRes, err := s.coll().UpdateOne(ctx, bson.M{"key": "key"}, bson.M{"$set": bson.M{"value": "value2"}})
	if err != nil || updateRes.ModifiedCount != 1 {
		fail("UpdateOne: modified=%d err=%v", updateRes.ModifiedCount, err)
	}

	var res2 bson.M
	sr, err = s.coll().FindOne(ctx, bson.M{"key": "key"})
	if err == nil {
		err = sr.Decode(&res2)
	}
	if err != nil || fmt.Sprint(res2["value"]) != "value2" {
		fail("FindOne after update: val=%v err=%v", res2["value"], err)
	}
	fmt.Printf("mongodb: InsertOne/FindOne/UpdateOne %v -> %v OK\n", res["value"], res2["value"])
}

func discoveryAndGovernance(c *StarterMongoDB.Client) {
	ctx := context.Background()
	discColl := c.Database("test").Collection("disc")
	if err := discColl.Drop(ctx); err != nil {
		fail("discovery DROP: %v", err)
	}
	if _, err := discColl.InsertOne(ctx, bson.M{"key": "key", "value": "disc-value"}); err != nil {
		fail("discovery InsertOne: %v", err)
	}

	var discRes bson.M
	sr, err := discColl.FindOne(ctx, bson.M{"key": "key"})
	if err == nil {
		err = sr.Decode(&discRes)
	}
	if err != nil || fmt.Sprint(discRes["value"]) != "disc-value" {
		fail("discovery FindOne: val=%v err=%v", discRes["value"], err)
	}
	fmt.Printf("discovery: mongodb resolved via backend -> value=%v OK\n", discRes["value"])

	// Burst of FindOne trips the rate limit on mongodb:mongo-cluster (action=find).
	var admitted, rejected int
	for range 15 {
		_, err := discColl.FindOne(ctx, bson.M{"key": "key"})
		switch {
		case err == nil:
			admitted++
		case errors.Is(err, chain.ErrRateLimited):
			rejected++
		default:
			fail("governance FindOne: %v", err)
		}
	}
	if rejected == 0 {
		fail("rate limit ineffective: admitted=%d rejected=%d", admitted, rejected)
	}
	fmt.Printf("governance: find rate limit admitted=%d rejected=%d\n", admitted+1, rejected)
}

func health() {
	const base = "http://127.0.0.1:9370"
	mustStatus(base+"/health", http.StatusOK)
	mustStatus(base+"/readyz", http.StatusOK)
	fmt.Println("health: actuator probes UP (mongodb health.Indicator aggregated)")
}

func observability() {
	if err := otelsmoke.Verify("http://127.0.0.1:9370/metrics", "go_goroutine_count", "mongodb-example"); err != nil {
		fail("%v", err)
	}
}

func mustStatus(url string, want int) {
	resp, err := http.Get(url)
	if err != nil {
		fail("request %s: %v", url, err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != want {
		fail("unexpected status for %s: got %d want %d", url, resp.StatusCode, want)
	}
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "FAIL: "+format+"\n", args...)
	os.Exit(1)
}

func init() {
	var execDir string
	_, filename, _, ok := runtime.Caller(0)
	if ok {
		execDir = filepath.Dir(filename)
	}
	if err := os.Chdir(execDir); err != nil {
		panic(err)
	}
	workDir, err := os.Getwd()
	if err != nil {
		panic(err)
	}
	fmt.Println(workDir)
}
