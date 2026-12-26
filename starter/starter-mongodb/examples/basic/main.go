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

// Package main is starter-mongodb's basic example: HealthCheck plus
// InsertOne/FindOne/UpdateOne against MongoDB. Discovery, governance and
// observability each live in their own sibling example.
package main

import (
	"context"
	"fmt"

	"go-spring.org/cloud/smoke"
	"go-spring.org/spring/gs"
	StarterMongoDB "go-spring.org/starter-mongodb"
	"go.mongodb.org/mongo-driver/v2/bson"
)

type Service struct {
	Mongo *StarterMongoDB.Client `autowire:"a"`
}

func (s *Service) coll() *StarterMongoDB.Collection {
	return s.Mongo.Database("test").Collection("kv")
}

func main() {
	gs.Provide(&Service{}).As[gs.Rooter]()

	smoke.Run(runTest, "the CRUD smoke runs once on startup and exits.")
}

func runTest(ctx context.Context, ts *struct {
	Service *Service `autowire:""`
}) {
	mongoCRUD(ctx, ts.Service)
}

func mongoCRUD(ctx context.Context, s *Service) {
	if err := StarterMongoDB.HealthCheck(ctx, s.Mongo); err != nil {
		smoke.Fail("HealthCheck: %v", err)
	}
	if err := s.coll().Drop(ctx); err != nil {
		smoke.Fail("DROP: %v", err)
	}

	insertRes, err := s.coll().InsertOne(ctx, bson.M{"key": "key", "value": "value"})
	if err != nil || insertRes == nil || insertRes.InsertedID == nil {
		smoke.Fail("InsertOne: err=%v res=%v", err, insertRes)
	}

	var res bson.M
	sr, err := s.coll().FindOne(ctx, bson.M{"key": "key"})
	if err == nil {
		err = sr.Decode(&res)
	}
	if err != nil || fmt.Sprint(res["value"]) != "value" {
		smoke.Fail("FindOne: val=%v err=%v", res["value"], err)
	}

	updateRes, err := s.coll().UpdateOne(ctx, bson.M{"key": "key"}, bson.M{"$set": bson.M{"value": "value2"}})
	if err != nil || updateRes.ModifiedCount != 1 {
		smoke.Fail("UpdateOne: modified=%d err=%v", updateRes.ModifiedCount, err)
	}

	var res2 bson.M
	sr, err = s.coll().FindOne(ctx, bson.M{"key": "key"})
	if err == nil {
		err = sr.Decode(&res2)
	}
	if err != nil || fmt.Sprint(res2["value"]) != "value2" {
		smoke.Fail("FindOne after update: val=%v err=%v", res2["value"], err)
	}
	fmt.Printf("mongodb: InsertOne/FindOne/UpdateOne %v -> %v OK\n", res["value"], res2["value"])
}
