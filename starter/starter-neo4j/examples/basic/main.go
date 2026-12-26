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

// Package main is starter-neo4j's basic example: HealthCheck plus Cypher CRUD
// against Neo4j. Discovery, driver, governance and observability each live in
// their own sibling example.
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
	Neo4j *StarterNeo4j.Client `autowire:"graph"`
}

func (s *Service) query(ctx context.Context, cypher string, params map[string]any) (*neo4j.EagerResult, error) {
	return StarterNeo4j.ExecuteQuery(ctx, s.Neo4j, cypher, params, neo4j.EagerResultTransformer)
}

func main() {
	gs.Provide(&Service{}).As[gs.Rooter]()

	smoke.Run(runTest, "the Cypher CRUD smoke runs once on startup and exits.")
}

func runTest(ctx context.Context, ts *struct {
	Service *Service `autowire:""`
}) {
	neo4jCRUD(ctx, ts.Service)
}

func neo4jCRUD(ctx context.Context, s *Service) {
	if err := StarterNeo4j.HealthCheck(ctx, s.Neo4j); err != nil {
		smoke.Fail("HealthCheck: %v", err)
	}

	if _, err := s.query(ctx,
		"MERGE (p:Person {name: $name}) SET p.age = $age RETURN p",
		map[string]any{"name": "alice", "age": 30}); err != nil {
		smoke.Fail("MERGE: %v", err)
	}

	res, err := s.query(ctx,
		"MATCH (p:Person {name: $name}) RETURN p.age AS age",
		map[string]any{"name": "alice"})
	if err != nil || len(res.Records) == 0 {
		smoke.Fail("MATCH: err=%v records=%d", err, len(res.Records))
	}
	age, _ := res.Records[0].Get("age")
	if age != int64(30) {
		smoke.Fail("age expected 30, got %v", age)
	}

	if _, err := s.query(ctx,
		"MERGE (a:Person {name: $a}) MERGE (b:Person {name: $b}) MERGE (a)-[:KNOWS]->(b)",
		map[string]any{"a": "alice", "b": "bob"}); err != nil {
		smoke.Fail("relationship MERGE: %v", err)
	}
	res, err = s.query(ctx,
		"MATCH (:Person {name: $a})-[r:KNOWS]->(:Person {name: $b}) RETURN count(r) AS c",
		map[string]any{"a": "alice", "b": "bob"})
	if err != nil || len(res.Records) == 0 {
		smoke.Fail("relationship count: err=%v", err)
	}
	count, _ := res.Records[0].Get("c")
	if count != int64(1) {
		smoke.Fail("relationship count expected 1, got %v", count)
	}

	if _, err := s.query(ctx,
		"MATCH (p:Person) WHERE p.name IN $names DETACH DELETE p",
		map[string]any{"names": []any{"alice", "bob"}}); err != nil {
		smoke.Fail("cleanup: %v", err)
	}
	fmt.Printf("neo4j: MERGE/MATCH/Relationship OK (age=%v knows=%v)\n", age, count)
}
