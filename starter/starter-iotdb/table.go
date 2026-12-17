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

// table.go adapts the table-model pool and session. Close returns a pooled
// table session to its pool, so it is the release path here.

package StarterIoTDB

import (
	"context"

	"github.com/apache/iotdb-client-go/v2/client"
	"go-spring.org/stdlib/errutil"
)

// tablePool lends pooled table sessions.
type tablePool struct {
	pool *client.TableSessionPool
}

// acquire borrows one table session.
func (p *tablePool) acquire() (session, error) {
	s, err := p.pool.GetSession()
	if err != nil {
		return nil, err
	}
	if s == nil {
		return nil, errutil.Explain(nil, "iotdb: table session pool returned a nil session")
	}
	return &tableSession{session: s}, nil
}

// close closes the pool.
func (p *tablePool) close() {
	if p.pool != nil {
		p.pool.Close()
	}
}

// tableSession drives one borrowed table session.
type tableSession struct {
	session client.ITableSession
}

// insert writes a relational tablet through the table session.
func (s *tableSession) insert(ctx context.Context, tablet *client.Tablet) error {
	if err := checkContext(ctx); err != nil {
		return err
	}
	if tablet == nil {
		return errutil.Explain(nil, "iotdb: nil tablet")
	}
	return s.session.Insert(tablet)
}

// exec runs a non-query statement through the table session.
func (s *tableSession) exec(ctx context.Context, sql string) error {
	if err := checkContext(ctx); err != nil {
		return err
	}
	return s.session.ExecuteNonQueryStatement(sql)
}

// query runs a query through the table session and returns its result set.
func (s *tableSession) query(ctx context.Context, sql string) (*client.SessionDataSet, error) {
	if err := checkContext(ctx); err != nil {
		return nil, err
	}
	return s.session.ExecuteQueryStatement(sql, queryTimeout(ctx))
}

// ping runs a read-only query. The table session interface has no Ping, so the
// smallest useful round trip is a metadata query.
func (s *tableSession) ping(ctx context.Context) error {
	if err := checkContext(ctx); err != nil {
		return err
	}
	dataSet, err := s.session.ExecuteQueryStatement(healthQuery, queryTimeout(ctx))
	if err != nil {
		return err
	}
	if dataSet == nil {
		return nil
	}
	return dataSet.Close()
}

// release returns the borrowed table session to the pool.
func (s *tableSession) release() error {
	return s.session.Close()
}
