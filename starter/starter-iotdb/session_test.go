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

package StarterIoTDB

import (
	"context"
	"testing"
	"time"
)

func TestQueryTimeout(t *testing.T) {
	if got := queryTimeout(context.Background()); got != nil {
		t.Fatalf("queryTimeout without a deadline=%v, want nil", got)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	got := queryTimeout(ctx)
	if got == nil || *got <= 0 {
		t.Fatalf("queryTimeout with a deadline=%v, want positive", got)
	}
}

func TestRejectSessionStateSQL(t *testing.T) {
	for _, sql := range []string{
		"USE db",
		" use db ",
		";\nUSE db",
		"\tuse db",
		"/* comment */ USE db",
		"/* multi\nline */ USE db",
		"-- comment\nUSE db",
		"-- comment\r\nUSE db",
		"SELECT 1; /* comment */ USE db",
		"SELECT 1;\n-- comment\nUSE db",
		"/* comment */\n-- comment\nUSE db",
	} {
		if err := rejectSessionStateSQL(sql); err == nil {
			t.Fatalf("rejectSessionStateSQL(%q) returned nil error", sql)
		}
	}
	for _, sql := range []string{
		"",
		"SELECT * FROM t",
		"user",
		"CREATE DATABASE db",
		"SELECT 'USE' FROM t",
		"SELECT \"USE\" FROM t",
		"SELECT `USE` FROM t",
		"SELECT /* USE */ 1",
		"-- USE db\nSELECT 1",
		"SELECT 1; SELECT 2",
		"CREATE TABLE use_table (x INT)",
		"SELECT '; USE db' FROM t",
		"SELECT 'it''s; USE db' FROM t",
		"SELECT 'it\\'s; USE db' FROM t",
	} {
		if err := rejectSessionStateSQL(sql); err != nil {
			t.Fatalf("rejectSessionStateSQL(%q) returned error: %v", sql, err)
		}
	}
}
