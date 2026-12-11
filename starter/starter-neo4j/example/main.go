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

// Command example is starter-neo4j's example: Cypher CRUD + custom Driver
// bean, plus discovery, outbound rate-limit governance, actuator health
// probes, and OTel always on with "otel" profile export to Jaeger.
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

	"github.com/neo4j/neo4j-go-driver/v5/neo4j"
	"go-spring.org/cloud/governance"
	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	_ "go-spring.org/starter-actuator"
	StarterNeo4j "go-spring.org/starter-neo4j"
	_ "go-spring.org/starter-otel"
	otelsmoke "go-spring.org/starter-otel/smoke"
)

func init() {
	// A custom Driver bean, named so each entry can cite it in its ${driver}
	// key. It sits beside the bundled DefaultDriver rather than replacing it.
	gs.Provide(func() StarterNeo4j.Driver {
		return AnotherNeo4jDriver{}
	}).Name("another").Caller(1)
}

type AnotherNeo4jDriver struct {
	StarterNeo4j.DefaultDriver
}

func (d AnotherNeo4jDriver) CreateClient(ctx context.Context, name string, c StarterNeo4j.Config, runtime *governance.Runtime) (*StarterNeo4j.Client, error) {
	log.Info(context.Background(), log.TagAppDef, "AnotherNeo4jDriver::CreateClient")
	return d.DefaultDriver.CreateClient(ctx, name, c, runtime)
}

type Service struct {
	Neo4j     *StarterNeo4j.Client `autowire:"graph"`
	DiscNeo4j *StarterNeo4j.Client `autowire:"disc"`
}

func (s *Service) query(ctx context.Context, cypher string, params map[string]any) (*neo4j.EagerResult, error) {
	return StarterNeo4j.ExecuteQuery(ctx, s.Neo4j, cypher, params, neo4j.EagerResultTransformer)
}

func main() {
	svrBean := gs.Provide(&Service{}).As[gs.Rooter]()

	gs.RunSmoke(func() {
		time.Sleep(500 * time.Millisecond)
		runTest(svrBean.Interface().(*Service))
	}, "curl http://127.0.0.1:9370/readyz")
}

func runTest(s *Service) {
	neo4jCRUD(s)
	discoveryAndGovernance(s.DiscNeo4j)
	health()
	observability()
}

func neo4jCRUD(s *Service) {
	ctx := context.Background()
	if err := StarterNeo4j.HealthCheck(ctx, s.Neo4j); err != nil {
		fail("HealthCheck: %v", err)
	}

	if _, err := s.query(ctx,
		"MERGE (p:Person {name: $name}) SET p.age = $age RETURN p",
		map[string]any{"name": "alice", "age": 30}); err != nil {
		fail("MERGE: %v", err)
	}

	res, err := s.query(ctx,
		"MATCH (p:Person {name: $name}) RETURN p.age AS age",
		map[string]any{"name": "alice"})
	if err != nil || len(res.Records) == 0 {
		fail("MATCH: err=%v records=%d", err, len(res.Records))
	}
	age, _ := res.Records[0].Get("age")
	if age != int64(30) {
		fail("age expected 30, got %v", age)
	}

	if _, err := s.query(ctx,
		"MERGE (a:Person {name: $a}) MERGE (b:Person {name: $b}) MERGE (a)-[:KNOWS]->(b)",
		map[string]any{"a": "alice", "b": "bob"}); err != nil {
		fail("relationship MERGE: %v", err)
	}
	res, err = s.query(ctx,
		"MATCH (:Person {name: $a})-[r:KNOWS]->(:Person {name: $b}) RETURN count(r) AS c",
		map[string]any{"a": "alice", "b": "bob"})
	if err != nil || len(res.Records) == 0 {
		fail("relationship count: err=%v", err)
	}
	count, _ := res.Records[0].Get("c")
	if count != int64(1) {
		fail("relationship count expected 1, got %v", count)
	}

	if _, err := s.query(ctx,
		"MATCH (p:Person) WHERE p.name IN $names DETACH DELETE p",
		map[string]any{"names": []any{"alice", "bob"}}); err != nil {
		fail("cleanup: %v", err)
	}
	fmt.Printf("neo4j: MERGE/MATCH/Relationship OK (age=%v knows=%v)\n", age, count)
}

func discoveryAndGovernance(c *StarterNeo4j.Client) {
	ctx := context.Background()
	discRes, err := StarterNeo4j.ExecuteQuery(ctx, c, "RETURN 1 AS ok", nil, neo4j.EagerResultTransformer)
	if err != nil || len(discRes.Records) == 0 {
		fail("discovery query: %v", err)
	}
	ok, _ := discRes.Records[0].Get("ok")
	if ok != int64(1) {
		fail("discovery query expected 1, got %v", ok)
	}
	fmt.Printf("discovery: neo4j resolved via backend -> ok=%v\n", ok)

	var admitted, rejected int
	for range 15 {
		_, err := StarterNeo4j.ExecuteQuery(ctx, c, "RETURN 1", nil, neo4j.EagerResultTransformer)
		switch {
		case err == nil:
			admitted++
		case errors.Is(err, chain.ErrRateLimited):
			rejected++
		default:
			fail("governance RETURN 1: %v", err)
		}
	}
	if rejected == 0 {
		fail("rate limit ineffective: admitted=%d rejected=%d", admitted, rejected)
	}
	fmt.Printf("governance: rate limit admitted=%d rejected=%d\n", admitted+1, rejected)
}

func health() {
	const base = "http://127.0.0.1:9370"
	mustStatus(base+"/health", http.StatusOK)
	mustStatus(base+"/readyz", http.StatusOK)
	fmt.Println("health: actuator probes UP (neo4j health.Indicator aggregated)")
}

func observability() {
	if err := otelsmoke.Verify("http://127.0.0.1:9370/metrics", "go_goroutine_count", "neo4j-example"); err != nil {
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
