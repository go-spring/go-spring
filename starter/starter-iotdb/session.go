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

// session.go holds the model-neutral session seam: the small surface the
// Client drives, the pool that lends sessions, and the context-to-timeout
// translation the two models share. table.go and tree.go implement it over the
// client library's two session types.

package StarterIoTDB

import (
	"context"
	"strings"
	"time"

	"github.com/apache/iotdb-client-go/v2/client"
	"go-spring.org/stdlib/errutil"
)

// session is one borrowed IoTDB session. The implementation decides whether it
// is the table or the tree session type; the Client never sees that type.
type session interface {
	insert(tablet *client.Tablet) error
	exec(sql string) error
	query(ctx context.Context, sql string) (dataSet, error)
	ping(ctx context.Context) error
	release() error
}

// dataSet is the result set seam: the two models return the same library type,
// and this wrapper lets tests stand in for it while keeping the raw handle for
// the non-RPC typed getters.
type dataSet interface {
	Next() (bool, error)
	Close() error
	raw() *client.SessionDataSet
}

// clientDataSet adapts the library's result set to [dataSet].
type clientDataSet struct {
	ds *client.SessionDataSet
}

func (d *clientDataSet) Next() (bool, error) { return d.ds.Next() }

func (d *clientDataSet) Close() error { return d.ds.Close() }

func (d *clientDataSet) raw() *client.SessionDataSet { return d.ds }

// sessionPool lends sessions from one model-specific pool.
type sessionPool interface {
	acquire() (session, error)
	close()
}

// queryResult is the value a successful query attempt returns from the
// governed chain. The session stays checked out until the callback has
// finished with the data set.
type queryResult struct {
	session session
	dataSet dataSet
}

// checkContext reports whether the operation's context has already ended. The
// client library's ordinary calls take no context; this check lets the starter
// avoid starting work after a cancellation while the deadline still applies to
// the parts the library accepts (queries and the tree-model Ping).
func checkContext(ctx context.Context) error {
	return ctx.Err()
}

// queryTimeout converts the context deadline into the millisecond timeout the
// library's query methods take. A query with no context deadline passes nil,
// leaving the library without a query timeout.
func queryTimeout(ctx context.Context) *int64 {
	deadline, ok := ctx.Deadline()
	if !ok {
		return nil
	}
	ms := time.Until(deadline).Milliseconds()
	if ms < 1 {
		ms = 1
	}
	return &ms
}

// rejectSessionStateSQL refuses USE through the common SQL entry points. The
// Client lends a pooled session for one operation and immediately returns it,
// so a session-scoped USE would either have no effect on the next call or leak
// into another borrower. The instance's database is the supported way to
// select a database.
//
// The scan skips comments and quoted text and recognizes USE only at a
// statement boundary. Leading comments such as "/* c */ USE db" and
// "-- c\nUSE db" therefore cannot bypass the check; neither can a later
// statement in a multi-statement input. The same word inside a comment, string
// literal or quoted identifier is left alone.
//
// Keep this a lexer, not substring or regex matching: comments, quoting and
// statement boundaries are the regression cases in session_test.go.
func rejectSessionStateSQL(sql string) error {
	atStatementStart := true
	for i := 0; i < len(sql); {
		switch c := sql[i]; {
		case isSQLWhitespace(c):
			i++
		case c == ';':
			atStatementStart = true
			i++
		case c == '-' && i+1 < len(sql) && sql[i+1] == '-':
			i += 2
			for i < len(sql) && sql[i] != '\n' && sql[i] != '\r' {
				i++
			}
		case c == '/' && i+1 < len(sql) && sql[i+1] == '*':
			i += 2
			for i+1 < len(sql) && !(sql[i] == '*' && sql[i+1] == '/') {
				i++
			}
			if i+1 < len(sql) {
				i += 2
			} else {
				i = len(sql)
			}
		case c == '\'' || c == '"' || c == '`':
			i = skipSQLQuoted(sql, i)
			atStatementStart = false
		case isSQLWordStart(c):
			j := i + 1
			for j < len(sql) && isSQLWordPart(sql[j]) {
				j++
			}
			if atStatementStart && strings.EqualFold(sql[i:j], "use") {
				return errutil.Explain(nil, "iotdb: USE is not supported; set the instance's database instead")
			}
			atStatementStart = false
			i = j
		default:
			atStatementStart = false
			i++
		}
	}
	return nil
}

// skipSQLQuoted advances past one quoted token. A doubled quote and a
// backslash-escaped quote both stay inside the token, matching the escaping
// the client library already applies to SQL string literals.
func skipSQLQuoted(sql string, start int) int {
	quote := sql[start]
	for i := start + 1; i < len(sql); i++ {
		switch sql[i] {
		case '\\':
			i++
		case quote:
			if i+1 < len(sql) && sql[i+1] == quote {
				i++
				continue
			}
			return i + 1
		}
	}
	return len(sql)
}

func isSQLWhitespace(c byte) bool {
	switch c {
	case ' ', '\t', '\n', '\r', '\f', '\v':
		return true
	default:
		return false
	}
}

func isSQLWordStart(c byte) bool {
	return c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

func isSQLWordPart(c byte) bool {
	return isSQLWordStart(c) || (c >= '0' && c <= '9')
}
