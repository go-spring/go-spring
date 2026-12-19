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
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/gocql/gocql"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/smoke"
	StarterCassandra "go-spring.org/starter-cassandra"
)

type Service struct {
	Client *StarterCassandra.Client `autowire:"a"`
}

func main() {
	// Here `s` is not referenced by any other object,
	// so we need to register it as a root object.
	svrBean := gs.Provide(&Service{}).As[gs.Rooter]()

	smoke.Main(func() {
		time.Sleep(time.Millisecond * 500)
		runTest(svrBean.Interface().(*Service))
	}, "Follow the README commands in another terminal.")
}

// runTest exercises the Cassandra round trip: create keyspace and table,
// insert through the resilience-guarded Exec helper, read back through the
// embedded session's query path.
func runTest(s *Service) {
	ctx := context.Background()

	stmts := []string{
		"CREATE KEYSPACE IF NOT EXISTS demo WITH replication = {'class':'SimpleStrategy','replication_factor':1}",
		"CREATE TABLE IF NOT EXISTS demo.greetings (id int PRIMARY KEY, message text)",
	}
	for _, q := range stmts {
		if err := s.Client.Exec(ctx, q); err != nil {
			log.Error(ctx, log.TagAppDef, err, "EXEC failed", log.String("q", q))
			os.Exit(1)
		}
	}
	if err := s.Client.Exec(ctx, "INSERT INTO demo.greetings (id, message) VALUES (1, 'hello') IF NOT EXISTS"); err != nil {
		log.Error(ctx, log.TagAppDef, err, "EXEC failed (insert)")
		os.Exit(1)
	}

	var msg string
	if err := s.Client.Query("SELECT message FROM demo.greetings WHERE id = 1").Scan(ctx, &msg); err != nil || msg != "hello" {
		log.Error(ctx, log.TagAppDef, err, "QUERY failed: msg", log.String("msg", msg))
		os.Exit(1)
	}

	// The batch path is governed like a statement: NewBatch returns the curated
	// handle, Exec runs it as one governed call.
	batch := s.Client.NewBatch(gocql.LoggedBatch)
	batch.Query("INSERT INTO demo.greetings (id, message) VALUES (?, ?)", 2, "hi")
	batch.Query("INSERT INTO demo.greetings (id, message) VALUES (?, ?)", 3, "bye")
	if err := batch.Exec(ctx); err != nil {
		log.Error(ctx, log.TagAppDef, err, "EXEC failed (batch)")
		os.Exit(1)
	}
	var batched string
	if err := s.Client.Query("SELECT message FROM demo.greetings WHERE id = 3").Scan(ctx, &batched); err != nil || batched != "bye" {
		log.Error(ctx, log.TagAppDef, err, "QUERY failed (batch): msg", log.String("msg", batched))
		os.Exit(1)
	}

	// Paged scan: every page is its own governed call. PageSize(2) over three
	// rows makes the iterator fetch a second page through the chain, which the
	// unit tests cannot exercise without a live cluster.
	pageSize := 2
	iter, err := s.Client.Query("SELECT id FROM demo.greetings WHERE id IN (1, 2, 3)").PageSize(pageSize).Iter(ctx)
	if err != nil {
		log.Error(ctx, log.TagAppDef, err, "ITER failed")
		os.Exit(1)
	}
	rows := 0
	var id int
	for iter.Scan(&id) {
		rows++
	}
	if err := iter.Close(); err != nil {
		log.Error(ctx, log.TagAppDef, err, "ITER failed (close)")
		os.Exit(1)
	}
	if rows != 3 {
		log.Error(ctx, log.TagAppDef, fmt.Errorf("want 3 rows, got %d", rows), "paged scan failed")
		os.Exit(1)
	}

	fmt.Println("Cassandra round trip OK:", msg, batched, "rows:", rows)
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
