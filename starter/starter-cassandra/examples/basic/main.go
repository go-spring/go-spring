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
	"fmt"

	"github.com/gocql/gocql"
	"go-spring.org/cloud/smoke"
	"go-spring.org/spring/gs"
	StarterCassandra "go-spring.org/starter-cassandra"
)

type Service struct {
	Client *StarterCassandra.Client `autowire:"a"`
}

func main() {
	// Here `s` is not referenced by any other object,
	// so we need to register it as a root object.
	gs.Provide(&Service{}).As[gs.Rooter]()

	smoke.Run(runTest, "Follow the README commands in another terminal.")
}

// runTest exercises the Cassandra round trip: create keyspace and table,
// insert through the resilience-guarded Exec helper, read back through the
// embedded session's query path.
func runTest(ctx context.Context, ts *struct {
	Service *Service `autowire:""`
}) {
	s := ts.Service

	stmts := []string{
		"CREATE KEYSPACE IF NOT EXISTS demo WITH replication = {'class':'SimpleStrategy','replication_factor':1}",
		"CREATE TABLE IF NOT EXISTS demo.greetings (id int PRIMARY KEY, message text)",
	}
	for _, q := range stmts {
		if err := s.Client.Exec(ctx, q); err != nil {
			smoke.Fail("EXEC failed: %v, q=%v", err, q)
		}
	}
	if err := s.Client.Exec(ctx, "INSERT INTO demo.greetings (id, message) VALUES (1, 'hello') IF NOT EXISTS"); err != nil {
		smoke.Fail("EXEC failed (insert): %v", err)
	}

	var msg string
	if err := s.Client.Query("SELECT message FROM demo.greetings WHERE id = 1").Scan(ctx, &msg); err != nil || msg != "hello" {
		smoke.Fail("QUERY failed: err=%v, msg=%v", err, msg)
	}

	// The batch path is governed like a statement: NewBatch returns the curated
	// handle, Exec runs it as one governed call.
	batch := s.Client.NewBatch(gocql.LoggedBatch)
	batch.Query("INSERT INTO demo.greetings (id, message) VALUES (?, ?)", 2, "hi")
	batch.Query("INSERT INTO demo.greetings (id, message) VALUES (?, ?)", 3, "bye")
	if err := batch.Exec(ctx); err != nil {
		smoke.Fail("EXEC failed (batch): %v", err)
	}
	var batched string
	if err := s.Client.Query("SELECT message FROM demo.greetings WHERE id = 3").Scan(ctx, &batched); err != nil || batched != "bye" {
		smoke.Fail("QUERY failed (batch): err=%v, msg=%v", err, batched)
	}

	// Paged scan: every page is its own governed call. PageSize(2) over three
	// rows makes the iterator fetch a second page through the chain, which the
	// unit tests cannot exercise without a live cluster.
	pageSize := 2
	iter, err := s.Client.Query("SELECT id FROM demo.greetings WHERE id IN (1, 2, 3)").PageSize(pageSize).Iter(ctx)
	if err != nil {
		smoke.Fail("ITER failed: %v", err)
	}
	rows := 0
	var id int
	for iter.Scan(&id) {
		rows++
	}
	if err := iter.Close(); err != nil {
		smoke.Fail("ITER failed (close): %v", err)
	}
	if rows != 3 {
		smoke.Fail("paged scan failed: want 3 rows, got %d", rows)
	}

	fmt.Println("Cassandra round trip OK:", msg, batched, "rows:", rows)
}
