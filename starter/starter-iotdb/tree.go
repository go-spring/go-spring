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

// tree.go adapts the tree-model pool and session. A pooled tree session is
// returned with SessionPool.PutBack, not with Session.Close: Close closes the
// underlying connection.

package StarterIoTDB

import (
	"context"

	"github.com/apache/iotdb-client-go/v2/client"
	"go-spring.org/stdlib/errutil"
)

// treeSessionOps is the slice of the tree session the starter drives. It lets
// tests stand in for the concrete session value.
type treeSessionOps interface {
	InsertTablet(tablet *client.Tablet, sorted bool) error
	ExecuteNonQueryStatement(sql string) error
	ExecuteQueryStatement(sql string, timeoutMs *int64) (*client.SessionDataSet, error)
	Ping(ctx context.Context) error
}

// treePool lends pooled tree sessions.
type treePool struct {
	pool *client.SessionPool
}

// acquire borrows one tree session. The value returned by GetSession is the
// one PutBack receives later, so the closure captures that same variable.
func (p *treePool) acquire() (session, error) {
	s, err := p.pool.GetSession()
	if err != nil {
		return nil, err
	}
	return &treeSession{
		ops: &s,
		releaseFn: func() error {
			p.pool.PutBack(s)
			return nil
		},
	}, nil
}

// close closes the pool.
func (p *treePool) close() {
	if p.pool != nil {
		p.pool.Close()
	}
}

// treeSession drives one borrowed tree session.
type treeSession struct {
	ops       treeSessionOps
	releaseFn func() error
}

// insert writes a time-series tablet through the tree session.
func (s *treeSession) insert(ctx context.Context, tablet *client.Tablet) error {
	if err := checkContext(ctx); err != nil {
		return err
	}
	if tablet == nil {
		return errutil.Explain(nil, "iotdb: nil tablet")
	}
	return s.ops.InsertTablet(tablet, false)
}

// exec runs a non-query statement through the tree session.
func (s *treeSession) exec(ctx context.Context, sql string) error {
	if err := checkContext(ctx); err != nil {
		return err
	}
	return s.ops.ExecuteNonQueryStatement(sql)
}

// query runs a query through the tree session and returns its result set.
func (s *treeSession) query(ctx context.Context, sql string) (*client.SessionDataSet, error) {
	if err := checkContext(ctx); err != nil {
		return nil, err
	}
	return s.ops.ExecuteQueryStatement(sql, queryTimeout(ctx))
}

// ping uses the tree session's own connection check, which accepts a context.
func (s *treeSession) ping(ctx context.Context) error {
	if err := checkContext(ctx); err != nil {
		return err
	}
	return s.ops.Ping(ctx)
}

// release returns the borrowed tree session to the pool.
func (s *treeSession) release() error {
	if s.releaseFn == nil {
		return nil
	}
	return s.releaseFn()
}
