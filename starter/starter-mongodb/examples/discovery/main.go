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

// Package main is starter-mongodb's discovery example: the client resolves its
// address through a discovery backend instead of a configured URI host.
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
	DiscMongo *StarterMongoDB.Client `autowire:"disc"`
}

func main() {
	gs.Provide(&Service{}).As[gs.Rooter]()

	smoke.Run(runTest, "the discovery smoke runs once on startup and exits.")
}

func runTest(ctx context.Context, ts *struct {
	Service *Service `autowire:""`
}) {
	discoveryRoundTrip(ctx, ts.Service.DiscMongo)
}

// discoveryRoundTrip proves the "disc" instance dials the address the backend
// resolved, not the dummy URI host in config.
func discoveryRoundTrip(ctx context.Context, c *StarterMongoDB.Client) {
	discColl := c.Database("test").Collection("disc")
	if err := discColl.Drop(ctx); err != nil {
		smoke.Fail("discovery DROP: %v", err)
	}
	if _, err := discColl.InsertOne(ctx, bson.M{"key": "key", "value": "disc-value"}); err != nil {
		smoke.Fail("discovery InsertOne: %v", err)
	}

	var discRes bson.M
	sr, err := discColl.FindOne(ctx, bson.M{"key": "key"})
	if err == nil {
		err = sr.Decode(&discRes)
	}
	if err != nil || fmt.Sprint(discRes["value"]) != "disc-value" {
		smoke.Fail("discovery FindOne: val=%v err=%v", discRes["value"], err)
	}
	fmt.Printf("discovery: mongodb resolved via backend -> value=%v OK\n", discRes["value"])
}
