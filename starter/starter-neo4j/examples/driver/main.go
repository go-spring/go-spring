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

// Package main is starter-neo4j's driver example: a custom Driver bean
// selected by the entry's ${driver} key wraps the bundled DefaultDriver and
// builds the client without touching any other instance.
package main

import (
	"context"
	"fmt"

	"github.com/neo4j/neo4j-go-driver/v5/neo4j"
	"go-spring.org/cloud/governance/dataplane/outbound"
	"go-spring.org/cloud/smoke"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	StarterNeo4j "go-spring.org/starter-neo4j"
)

func init() {
	// A custom Driver bean, named so each entry can cite it in its ${driver}
	// key. It sits beside the bundled DefaultDriver rather than replacing it.
	gs.Provide(func() StarterNeo4j.Driver {
		return AnotherNeo4jDriver{}
	}).Name("another")
}

type AnotherNeo4jDriver struct {
	StarterNeo4j.DefaultDriver
}

func (d AnotherNeo4jDriver) CreateClient(ctx context.Context, name string, config StarterNeo4j.Config, runtime *outbound.Runtime) (*StarterNeo4j.Client, error) {
	log.Info(ctx, log.TagAppDef, "AnotherNeo4jDriver::CreateClient")
	return d.DefaultDriver.CreateClient(ctx, name, config, runtime)
}

type Service struct {
	Neo4j *StarterNeo4j.Client `autowire:"graph"`
}

func (s *Service) query(ctx context.Context, cypher string, params map[string]any) (*neo4j.EagerResult, error) {
	return StarterNeo4j.ExecuteQuery(ctx, s.Neo4j, cypher, params, neo4j.EagerResultTransformer)
}

func main() {
	gs.Provide(&Service{}).As[gs.Rooter]()

	smoke.Run(runTest, "the driver smoke runs once on startup and exits.")
}

func runTest(ctx context.Context, ts *struct {
	Service *Service `autowire:""`
}) {
	s := ts.Service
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
		"MATCH (p:Person {name: $name}) DETACH DELETE p",
		map[string]any{"name": "alice"}); err != nil {
		smoke.Fail("cleanup: %v", err)
	}
	fmt.Printf("Driver example OK: Cypher CRUD via custom Driver (age=%v)\n", age)
}
