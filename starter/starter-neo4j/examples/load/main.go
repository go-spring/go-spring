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

// Package main is the load-test binary for starter-neo4j. It wires a Neo4j
// driver and drives a MERGE + count Cypher round-trip through the shared
// [loadtest] harness, printing throughput / latency percentiles / error
// breakdown.
package main

import (
	"context"
	"flag"
	"os"
	"time"

	"github.com/neo4j/neo4j-go-driver/v5/neo4j"
	"go-spring.org/cloud/experimental/loadtest"
	"go-spring.org/cloud/smoke"
	"go-spring.org/spring/gs"
	StarterNeo4j "go-spring.org/starter-neo4j"
)

// Service is the root bean holding the autowired client instance "load".
type Service struct {
	Neo4j *StarterNeo4j.Client `autowire:"load"`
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
	op := func(ctx context.Context) error {
		// MERGE is an idempotent write; RETURN count(n) makes the round-trip a
		// write+read in one Cypher call. The node is reused across iterations.
		_, err := StarterNeo4j.ExecuteQuery(ctx, s.Neo4j,
			"MERGE (n:LoadNode {id: $id}) RETURN count(n) AS c",
			map[string]any{"id": "load"},
			neo4j.EagerResultTransformer)
		return err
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
