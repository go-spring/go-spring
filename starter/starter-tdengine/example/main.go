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

	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/smoke"
	StarterTDengine "go-spring.org/starter-tdengine"
)

type Service struct {
	Client *StarterTDengine.Client `autowire:"a"`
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

// runTest exercises the TDengine round trip: create database + super table,
// write one meter row through the super table, write another through a bound
// prepared statement, read the aggregate back, and check that the server's
// rejection of a bad statement is blamed on the statement, not the endpoint.
func runTest(s *Service) {
	ctx := context.Background()

	stmts := []string{
		"CREATE DATABASE IF NOT EXISTS power",
		"CREATE STABLE IF NOT EXISTS power.meters (ts TIMESTAMP, current FLOAT) TAGS (location BINARY(24))",
		"INSERT INTO power.d001 USING power.meters TAGS('beijing') VALUES (NOW, 10.5)",
	}
	for _, q := range stmts {
		if _, err := s.Client.ExecContext(ctx, q); err != nil {
			log.Error(ctx, log.TagAppDef, err, "EXEC failed", log.String("q", q))
			os.Exit(1)
		}
	}

	// The parameter-binding path: preparing is a governed round of its own and
	// the statement's executions are governed too. (taosWS binds Exec's
	// arguments as the VALUES columns only — tags go in the SQL text.)
	stmt, err := s.Client.PrepareContext(ctx, "INSERT INTO power.d002 USING power.meters TAGS('shanghai') VALUES (?, ?)")
	if err != nil {
		log.Error(ctx, log.TagAppDef, err, "PREPARE failed")
		os.Exit(1)
	}
	if _, err = stmt.Exec(time.Now(), 11.5); err != nil {
		log.Error(ctx, log.TagAppDef, err, "STMT EXEC failed")
		os.Exit(1)
	}
	_ = stmt.Close()

	rows, err := s.Client.QueryContext(ctx, "SELECT COUNT(*) FROM power.meters")
	if err != nil {
		log.Error(ctx, log.TagAppDef, err, "QUERY failed")
		os.Exit(1)
	}
	defer rows.Close()
	if !rows.Next() {
		log.Error(ctx, log.TagAppDef, fmt.Errorf("QUERY failed: no rows"), "QUERY failed: no rows")
		os.Exit(1)
	}
	var n int
	if err = rows.Scan(&n); err != nil || n < 1 {
		log.Error(ctx, log.TagAppDef, err, "SCAN failed: n", log.Int("n", n))
		os.Exit(1)
	}

	// A server reply that carries an error is an answer (a verdict on the
	// statement), never endpoint-failure evidence.
	_, err = s.Client.ExecContext(ctx, "SELECT * FROM power.no_such_table")
	if err == nil || !chain.IsAnswerError(err) {
		log.Error(ctx, log.TagAppDef, err, "SERVER ERROR not marked as answer")
		os.Exit(1)
	}

	fmt.Println("TDengine round trip OK: rows =", n)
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
