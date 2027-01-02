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

// client.go is the resource entity of this starter: the Client wrapper
// applications inject, its constructors, the governed operations, and its
// destroy hook. The model-specific pool and session types stay private behind
// the session seam in session.go, table.go and tree.go.

package StarterIoTDB

import (
	"context"
	"sync"
	"time"

	"github.com/apache/iotdb-client-go/v2/client"
	"go-spring.org/cloud/governance/capability/label"
	"go-spring.org/cloud/governance/dataplane/outbound"
	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
	"go-spring.org/cloud/traffic"
	"go-spring.org/stdlib/errutil"
)

// Client is the wrapper bean IoTDB clients are injected as. Exactly one bean
// type serves both data models: Config.Model decides which native session pool
// the Driver builds, while the methods below expose the operations the two
// models share. [NewTableClient] and [NewTreeClient] are the model-specific
// constructors a custom [Driver] can use.
type Client struct {
	pool        sessionPool
	chain       InnerCall
	prop        traffic.Propagator
	pingTimeout time.Duration
	retryWrites bool

	closeOnce sync.Once
	closeErr  error
}

// NewTableClient wraps a table-model session pool. It is the constructor for a
// custom [Driver] that builds its own pool; cfg supplies the identity and the
// static timeout/retry baseline.
func NewTableClient(pool *client.TableSessionPool, cfg Config, runtime *outbound.Runtime) (*Client, error) {
	if pool == nil {
		return nil, errutil.Explain(nil, "iotdb: table session pool is nil")
	}
	return newClientWithPool(&tablePool{pool: pool}, cfg, runtime)
}

// NewTreeClient wraps a tree-model session pool. It is the constructor for a
// custom [Driver] that builds its own pool; cfg supplies the identity and the
// static timeout/retry baseline.
func NewTreeClient(pool *client.SessionPool, cfg Config, runtime *outbound.Runtime) (*Client, error) {
	if pool == nil {
		return nil, errutil.Explain(nil, "iotdb: tree session pool is nil")
	}
	return newClientWithPool(&treePool{pool: pool}, cfg, runtime)
}

// newClientWithPool assembles the complete Client — identity, chain and
// executor — over a model-specific pool. The runtime is required: a nil one is
// an assembly error, not a silent unprotected client.
func newClientWithPool(pool sessionPool, cfg Config, runtime *outbound.Runtime) (*Client, error) {
	if runtime == nil {
		return nil, errutil.Explain(nil, "iotdb: governance runtime is required")
	}
	service := label.ServiceLabel(iotdbSystem, cfg.ServiceName, serviceAddress(cfg))
	return &Client{
		pool:        pool,
		chain:       NewGuardCall(NewRawCall(), runtime.ExecutorFor(iotdbSystem, service, nil, cfg.TimeoutRetry), service),
		prop:        runtime.Traffic,
		pingTimeout: cfg.PingTimeout,
		retryWrites: cfg.RetryWrites,
	}, nil
}

// SetCallWrapper installs wrap over the client's call chain from now on. wrap
// is handed the current head and must return a layer that delegates down to it.
//
// Build-time only: call it after the client is assembled and before the first
// call.
func (o *Client) SetCallWrapper(wrap func(InnerCall) InnerCall) {
	o.chain = wrap(o.chain)
}

// Insert writes one tablet. The table model expects a relational tablet built
// with client.NewRelationalTablet; the tree model expects a time-series tablet
// built with client.NewTablet.
func (o *Client) Insert(ctx context.Context, tablet *client.Tablet) error {
	if tablet == nil {
		return errutil.Explain(nil, "iotdb: nil tablet")
	}
	if !o.retryWrites {
		ctx = resilience.NoRetry(ctx)
	}
	op := operation(ctx, o.prop, "insert", "")
	return o.chain.Run(ctx, op, func(attemptCtx context.Context) error {
		if err := attemptCtx.Err(); err != nil {
			return err
		}
		sess, err := o.pool.acquire()
		if err != nil {
			return err
		}
		if err := sess.insert(tablet); err != nil {
			_ = sess.release()
			return err
		}
		return sess.release()
	})
}

// Exec runs a non-query SQL statement through the model's SQL dialect. Session-
// scoped USE is refused; select the database through the instance config.
func (o *Client) Exec(ctx context.Context, sql string) error {
	if err := rejectSessionStateSQL(sql); err != nil {
		return err
	}
	if !o.retryWrites {
		ctx = resilience.NoRetry(ctx)
	}
	op := operation(ctx, o.prop, "exec", sql)
	return o.chain.Run(ctx, op, func(attemptCtx context.Context) error {
		if err := attemptCtx.Err(); err != nil {
			return err
		}
		sess, err := o.pool.acquire()
		if err != nil {
			return err
		}
		if err := sess.exec(sql); err != nil {
			_ = sess.release()
			return err
		}
		return sess.release()
	})
}

// Query runs a query and hands the governed result set to fn while the
// borrowed session is still checked out. fn must consume the rows before
// returning and must not retain them; the starter closes the result set and
// returns the session after fn returns. Each [Rows.Next] is governed as its
// own fetch call. Session-scoped USE is refused; select the database through
// the instance config.
func (o *Client) Query(ctx context.Context, sql string, fn func(*Rows) error) error {
	if fn == nil {
		return errutil.Explain(nil, "iotdb: query callback is nil")
	}
	if err := rejectSessionStateSQL(sql); err != nil {
		return err
	}
	op := operation(ctx, o.prop, "query", sql)
	var result queryResult
	err := o.chain.Run(ctx, op, func(attemptCtx context.Context) error {
		if err := attemptCtx.Err(); err != nil {
			return err
		}
		sess, err := o.pool.acquire()
		if err != nil {
			return err
		}
		dataSet, err := sess.query(attemptCtx, sql)
		if err != nil {
			_ = sess.release()
			return err
		}
		if dataSet == nil {
			_ = sess.release()
			return errutil.Explain(nil, "iotdb: query returned a nil result set")
		}
		result = queryResult{session: sess, dataSet: dataSet}
		return nil
	})
	if err != nil {
		return err
	}
	defer func() {
		_ = result.dataSet.Close()
		_ = result.session.release()
	}()
	rows := &Rows{
		SessionDataSet: result.dataSet.raw(),
		dataSet:        result.dataSet,
		chain:          o.chain,
		prop:           o.prop,
		sql:            sql,
	}
	return fn(rows)
}

// Close releases the governance executor and closes the pool. It is the gs
// destroy method and is idempotent: repeated calls return the first result
// without touching the pool again.
func (o *Client) Close() error {
	o.closeOnce.Do(func() {
		o.closeErr = o.chain.Release()
		o.pool.close()
	})
	return o.closeErr
}
