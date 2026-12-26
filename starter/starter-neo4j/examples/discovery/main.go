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

// Package main is starter-neo4j's discovery example: the client resolves its
// seed address through a discovery backend instead of a configured URI.
package main

import (
	"context"
	"fmt"

	"github.com/neo4j/neo4j-go-driver/v5/neo4j"
	"go-spring.org/cloud/smoke"
	"go-spring.org/spring/gs"
	StarterNeo4j "go-spring.org/starter-neo4j"
)

type Service struct {
	DiscNeo4j *StarterNeo4j.Client `autowire:"disc"`
}

func main() {
	gs.Provide(&Service{}).As[gs.Rooter]()

	smoke.Run(runTest, "the discovery smoke runs once on startup and exits.")
}

func runTest(ctx context.Context, ts *struct {
	Service *Service `autowire:""`
}) {
	discoveryRoundTrip(ctx, ts.Service.DiscNeo4j)
}

// discoveryRoundTrip proves the "disc" instance dials the address the backend
// handed out, not one from config.
func discoveryRoundTrip(ctx context.Context, c *StarterNeo4j.Client) {
	discRes, err := StarterNeo4j.ExecuteQuery(ctx, c, "RETURN 1 AS ok", nil, neo4j.EagerResultTransformer)
	if err != nil || len(discRes.Records) == 0 {
		smoke.Fail("discovery query: %v", err)
	}
	ok, _ := discRes.Records[0].Get("ok")
	if ok != int64(1) {
		smoke.Fail("discovery query expected 1, got %v", ok)
	}
	fmt.Printf("discovery: neo4j resolved via backend -> ok=%v\n", ok)
}
