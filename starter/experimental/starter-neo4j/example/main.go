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

package main

import (
	"context"
	"flag"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"time"

	"github.com/neo4j/neo4j-go-driver/v5/neo4j"
	"go-spring.org/cloud/governance"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	StarterNeo4j "go-spring.org/starter-neo4j"
)

func init() {
	// Override the bundled default assembly with our own Driver BEAN. It is one
	// bean, so no gs.Module / conf.Bind is needed. Every client under
	// ${spring.neo4j} is built through it; the starter falls back to its
	// DefaultDriver only when no Driver bean is present.
	gs.Provide(func() StarterNeo4j.Driver {
		return AnotherNeo4jDriver{}
	}).Caller(1)
}

// AnotherNeo4jDriver is a custom implementation of the Driver interface. It
// is provided as a Driver BEAN (see init). Because a Driver bean is
// process-wide, this override delegates to the bundled default assembly
// ([StarterNeo4j.DefaultDriver]) so per-instance behavior (static URI or
// service discovery) is preserved — it exists to prove the override is
// injected, not to change assembly.
type AnotherNeo4jDriver struct {
	StarterNeo4j.DefaultDriver
}

func (d AnotherNeo4jDriver) CreateClient(ctx context.Context, c StarterNeo4j.Config, runtime *governance.Runtime) (*StarterNeo4j.Client, error) {
	log.Info(context.Background(), log.TagAppDef, "AnotherNeo4jDriver::CreateClient")
	return d.DefaultDriver.CreateClient(ctx, c, runtime)
}

type Service struct {
	Neo4j     *StarterNeo4j.Client `autowire:"graph"`
	DiscNeo4j *StarterNeo4j.Client `autowire:"disc"`
}

// query runs a Cypher statement and returns the eager result.
func (s *Service) query(ctx context.Context, cypher string, params map[string]any) (*neo4j.EagerResult, error) {
	return neo4j.ExecuteQuery(ctx, s.Neo4j, cypher, params, neo4j.EagerResultTransformer)
}

var manual = flag.Bool("manual", false, "run in manual verification mode (server stays up)")

func main() {
	flag.Parse()
	// Unset env vars that leak from the developer shell so runs are reproducible
	// and consistent with sibling examples.
	_ = os.Unsetenv("_")
	_ = os.Unsetenv("TERM")
	_ = os.Unsetenv("TERM_SESSION_ID")
	// Every client is built through the Driver bean registered in init
	// (AnotherNeo4jDriver); check its CreateClient log at startup.

	// Here `s` is not referenced by any other object,
	// so we need to register it as a root object.
	svrBean := gs.Provide(&Service{}).Export(gs.As[gs.Rooter]())

	// Define a handler to create a Person node.
	http.HandleFunc("/create", func(w http.ResponseWriter, r *http.Request) {
		s := svrBean.Interface().(*Service)
		_, err := s.query(r.Context(),
			"MERGE (p:Person {name: $name}) SET p.age = $age RETURN p",
			map[string]any{"name": "alice", "age": 30})
		if err != nil {
			_, _ = w.Write([]byte(err.Error()))
			return
		}
		_, _ = w.Write([]byte("OK"))
	})

	// Define a handler to read a Person node's age.
	http.HandleFunc("/get", func(w http.ResponseWriter, r *http.Request) {
		s := svrBean.Interface().(*Service)
		res, err := s.query(r.Context(),
			"MATCH (p:Person {name: $name}) RETURN p.age AS age",
			map[string]any{"name": "alice"})
		if err != nil {
			_, _ = w.Write([]byte(err.Error()))
			return
		}
		if len(res.Records) == 0 {
			_, _ = w.Write([]byte("not found"))
			return
		}
		age, _ := res.Records[0].Get("age")
		_, _ = w.Write([]byte(fmt.Sprintf("%v", age)))
	})

	if !*manual {
		go func() {
			time.Sleep(time.Millisecond * 500)
			runTest(svrBean.Interface().(*Service))
		}()
	} else {

		// Run the Go-Spring application.

		fmt.Println("=== Manual verification mode ===")
		fmt.Println("Server is running. Follow the README commands in another terminal.")
		fmt.Println("Press Ctrl+C to stop.")
	}
	gs.Run()

	// Example usage:
	//
	// ~ curl http://127.0.0.1:9090/create
	// OK%
	// ~ curl http://127.0.0.1:9090/get
	// 30%
}

func runTest(s *Service) {
	ctx := context.Background()

	// Feature 0: readiness probe — verify connectivity before exercising queries.
	if err := StarterNeo4j.HealthCheck(ctx, s.Neo4j); err != nil {
		log.Error(ctx, log.TagAppDef, err, "HealthCheck failed")
		os.Exit(1)
	}

	// Feature 1: CREATE / MERGE a node with properties.
	if _, err := s.query(ctx,
		"MERGE (p:Person {name: $name}) SET p.age = $age RETURN p",
		map[string]any{"name": "alice", "age": 30}); err != nil {
		log.Error(ctx, log.TagAppDef, err, "MERGE failed")
		os.Exit(1)
	}

	// Feature 2: MATCH the node back and verify its property.
	res, err := s.query(ctx,
		"MATCH (p:Person {name: $name}) RETURN p.age AS age",
		map[string]any{"name": "alice"})
	if err != nil || len(res.Records) == 0 {
		log.Error(ctx, log.TagAppDef, err, "MATCH failed", log.Any("err", err), log.Int("records", len(res.Records)))
		os.Exit(1)
	}
	age, _ := res.Records[0].Get("age")
	if age != int64(30) {
		log.Error(ctx, log.TagAppDef, fmt.Errorf("age expected 30, got %v", age), "age expected 30", log.Any("age", age))
		os.Exit(1)
	}

	// Feature 3: create a relationship then count it.
	if _, err := s.query(ctx,
		"MERGE (a:Person {name: $a}) MERGE (b:Person {name: $b}) MERGE (a)-[:KNOWS]->(b)",
		map[string]any{"a": "alice", "b": "bob"}); err != nil {
		log.Error(ctx, log.TagAppDef, err, "relationship MERGE failed")
		os.Exit(1)
	}
	res, err = s.query(ctx,
		"MATCH (:Person {name: $a})-[r:KNOWS]->(:Person {name: $b}) RETURN count(r) AS c",
		map[string]any{"a": "alice", "b": "bob"})
	if err != nil || len(res.Records) == 0 {
		log.Error(ctx, log.TagAppDef, err, "relationship count failed: err")
		os.Exit(1)
	}
	count, _ := res.Records[0].Get("c")
	if count != int64(1) {
		log.Error(ctx, log.TagAppDef, fmt.Errorf("relationship count expected 1, got %v", count), "relationship count expected 1", log.Any("count", count))
		os.Exit(1)
	}

	// Cleanup: remove the nodes created by this test.
	if _, err := s.query(ctx,
		"MATCH (p:Person) WHERE p.name IN $names DETACH DELETE p",
		map[string]any{"names": []any{"alice", "bob"}}); err != nil {
		log.Error(ctx, log.TagAppDef, err, "cleanup failed")
		os.Exit(1)
	}

	fmt.Println("Response from server: age:", age, "knows:", count)

	// Feature 4: the discovery-backed client. Its routing seed was spliced in
	// from the registered discovery backend (service-name=neo4j-cluster) at
	// startup, not taken from conf's dummy host, so a successful query proves
	// discovery is wired. The driver then owns server selection via its routing
	// table; discovery only remains as the router-refresh fallback.
	discRes, err := neo4j.ExecuteQuery(ctx, s.DiscNeo4j,
		"RETURN 1 AS ok", nil, neo4j.EagerResultTransformer)
	if err != nil || len(discRes.Records) == 0 {
		log.Error(ctx, log.TagAppDef, err, "discovery query failed: err")
		os.Exit(1)
	}
	ok, _ := discRes.Records[0].Get("ok")
	if ok != int64(1) {
		log.Error(ctx, log.TagAppDef, fmt.Errorf("discovery query expected 1, got %v", ok), "discovery query expected 1", log.Any("ok", ok))
		os.Exit(1)
	}
	fmt.Println("Response from discovered server: ok:", ok)

	syscall.Kill(os.Getpid(), syscall.SIGTERM)
}

// ----------------------------------------------------------------------------
// Change working directory
// ----------------------------------------------------------------------------

// init sets the working directory of the application to the directory
// where this source file resides.
// This ensures that any relative file operations are based on the source file location,
// not the process launch path.
func init() {
	var execDir string
	_, filename, _, ok := runtime.Caller(0)
	if ok {
		execDir = filepath.Dir(filename)
	}
	err := os.Chdir(execDir)
	if err != nil {
		panic(err)
	}
	workDir, err := os.Getwd()
	if err != nil {
		panic(err)
	}
	fmt.Println(workDir)
}
