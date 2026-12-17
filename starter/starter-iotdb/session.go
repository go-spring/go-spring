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
	insert(ctx context.Context, tablet *client.Tablet) error
	exec(ctx context.Context, sql string) error
	query(ctx context.Context, sql string) (*client.SessionDataSet, error)
	ping(ctx context.Context) error
	release() error
}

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
	dataSet *client.SessionDataSet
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

// rejectSessionStateSQL refuses USE through Exec. The Client lends a pooled
// session for one operation and immediately returns it, so a session-scoped
// USE would either have no effect on the next call or leak into another
// borrower. The instance's database is the supported way to select a database.
func rejectSessionStateSQL(sql string) error {
	fields := strings.Fields(strings.TrimLeft(sql, " \t\r\n;"))
	if len(fields) > 0 && strings.EqualFold(fields[0], "use") {
		return errutil.Explain(nil, "iotdb: USE is not supported through Exec; set the instance's database instead")
	}
	return nil
}
