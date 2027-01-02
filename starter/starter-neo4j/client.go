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

// client.go is the governed surface of the Neo4j driver: Client, Session and
// the two transaction handles, each method placing its driver call inside
// [run] (see run.go for why a wrapper is the only seam). Nothing is embedded —
// the old wrapper embedded neo4j.DriverWithContext, which promoted NewSession
// verbatim and let the whole session/transaction graph run around the chain —
// and the raw driver stays reachable through Raw() for whatever this file does
// not wrap. Whatever goes through Raw() is neither governed nor observed.

package StarterNeo4j

import (
	"context"
	"net/url"

	"github.com/neo4j/neo4j-go-driver/v5/neo4j"
	"go-spring.org/cloud/governance/capability/label"
	"go-spring.org/cloud/governance/dataplane/outbound"
	"go-spring.org/log"
	"go-spring.org/stdlib/netutil"
)

// Client is the wrapper bean Neo4j drivers are injected as: the governed entry
// into a deployment. [NewClient] is the only constructor, so a client can never
// exist without its identity. Navigation (NewSession) and the bookmark manager
// send nothing and are plain forwards; VerifyConnectivity is a governed call.
//
// Addressing is NOT per call here: routing across a cluster is the driver's
// own (see the ServerAddressResolver the Driver installs), so the executor is
// built without a picker.
type Client struct {
	// raw is the underlying driver, reached only inside this package: the
	// chain's tail and the methods the wrapper does not cover.
	raw neo4j.DriverWithContext
	// chain is the call chain every wrapped method runs through. Reorganize it
	// with [Client.SetCallWrapper]; build-time only.
	chain InnerCall
}

// SetCallWrapper installs wrap over the client's call chain from now on. wrap
// is handed the current head and must return a layer that delegates down to it —
// a layer that cuts the call off would bypass the executor.
//
// Build-time only: call it after the client is assembled and before the first
// call.
func (c *Client) SetCallWrapper(wrap func(InnerCall) InnerCall) {
	c.chain = wrap(c.chain)
}

// NewClient wraps a connected raw driver. raw must be ready for use — it is
// normally the Driver's product. The runtime is required:
// [outbound.Runtime.ExecutorFor] panics without a resilience manager, so a
// client can never silently exist unprotected. The picker is left nil on
// purpose (see the type note).
func NewClient(raw neo4j.DriverWithContext, cfg Config, runtime *outbound.Runtime) *Client {
	service := label.ServiceLabel(neo4jSystem, cfg.ServiceName, netutil.RedactURL(cfg.URI))
	return &Client{
		raw: raw,
		chain: NewGuardCall(NewRawCall(),
			runtime.ExecutorFor(neo4jSystem, service, nil, cfg.TimeoutRetry),
			service, runtime.Traffic, cfg.RetryWrites),
	}
}

// Raw returns the underlying driver. Calls on it bypass governance and
// observability entirely — including neo4j.ExecuteQuery, which takes a
// neo4j.DriverWithContext and would open a raw session.
func (c *Client) Raw() neo4j.DriverWithContext { return c.raw }

// NewSession opens a session, the unit of work the driver bounds a transaction
// to. It sends nothing; the session's own methods are governed. The session
// must be Closed by the caller, as in the driver.
func (c *Client) NewSession(ctx context.Context, config neo4j.SessionConfig) *Session {
	return &Session{raw: c.raw.NewSession(ctx, config), c: c}
}

// ExecuteQueryBookmarkManager returns the bookmark manager ExecuteQuery uses
// by default, for sharing bookmarks with manual sessions. It sends nothing.
func (c *Client) ExecuteQueryBookmarkManager() neo4j.BookmarkManager {
	return c.raw.ExecuteQueryBookmarkManager()
}

// Target returns the URL the driver was bootstrapped with.
func (c *Client) Target() url.URL { return c.raw.Target() }

// VerifyConnectivity checks that the driver can reach a server or cluster by
// establishing a network connection. The health probe does NOT come through
// here — it goes straight to the raw driver so that a readiness check
// reflects the backend rather than the rate limiter (see HealthCheck).
func (c *Client) VerifyConnectivity(ctx context.Context) error {
	_, err := run(ctx, c, AutoCommit, "verifyConnectivity", "", func(ctx context.Context) (struct{}, error) {
		return struct{}{}, c.raw.VerifyConnectivity(ctx)
	})
	return err
}

// Close releases the governance executor and closes the raw driver. It is
// the gs destroy method.
func (c *Client) Close() error {
	_ = c.chain.Release()
	return c.raw.Close(log.RootFields())
}

// session is the slice of neo4j.SessionWithContext the wrapper calls. It is
// named because the driver's interface has unexported methods and cannot be
// implemented outside the driver, while this slice can — so a test stands in
// for a session without a server.
type session interface {
	LastBookmarks() neo4j.Bookmarks
	BeginTransaction(ctx context.Context, configurers ...func(*neo4j.TransactionConfig)) (neo4j.ExplicitTransaction, error)
	ExecuteRead(ctx context.Context, work neo4j.ManagedTransactionWork, configurers ...func(*neo4j.TransactionConfig)) (any, error)
	ExecuteWrite(ctx context.Context, work neo4j.ManagedTransactionWork, configurers ...func(*neo4j.TransactionConfig)) (any, error)
	Run(ctx context.Context, cypher string, params map[string]any, configurers ...func(*neo4j.TransactionConfig)) (neo4j.ResultWithContext, error)
	Close(ctx context.Context) error
}

// TransactionWork is the callback a managed transaction runs, as
// Session.ExecuteRead/ExecuteWrite hand it to the application. It runs once:
// see [OpKind] for why the governance layer never re-runs a managed
// transaction.
type TransactionWork func(tx *Transaction) (any, error)

// Session is a governed handle for one driver session. Run and the two
// managed-transaction methods are governed calls; BeginTransaction opens a
// governed [ExplicitTransaction]; Close is a plain forward — releasing a
// session must never be rejected by a breaker that has opened underneath it.
type Session struct {
	raw session
	c   *Client
}

// Raw returns the underlying driver session; calls on it bypass governance.
func (s *Session) Raw() neo4j.SessionWithContext { return s.raw.(neo4j.SessionWithContext) }

// LastBookmarks returns the bookmarks the session has seen so far. It sends
// nothing.
func (s *Session) LastBookmarks() neo4j.Bookmarks { return s.raw.LastBookmarks() }

// Run runs a statement in auto-commit mode and returns a governed result whose
// pages are governed calls too. Per the configured retry policy this call may
// be re-run as a whole.
func (s *Session) Run(ctx context.Context, cypher string, params map[string]any,
	configurers ...func(*neo4j.TransactionConfig)) (*Result, error) {
	return newResult(ctx, s.c, AutoCommit, "run", cypher, func(ctx context.Context) (neo4j.ResultWithContext, error) {
		return s.raw.Run(ctx, cypher, params, configurers...)
	})
}

// ExecuteRead runs work in a read-only managed transaction. The governance
// layer applies timeout, breaker and limiter to the one call but no second
// run (see [OpKind]); the driver's own transaction retry is off. The
// statements work issues through its [Transaction] are governed calls too.
func (s *Session) ExecuteRead(ctx context.Context, work TransactionWork,
	configurers ...func(*neo4j.TransactionConfig)) (any, error) {
	return s.execute(ctx, "executeRead", work, s.raw.ExecuteRead, configurers)
}

// ExecuteWrite is [Session.ExecuteRead] for a write transaction.
func (s *Session) ExecuteWrite(ctx context.Context, work TransactionWork,
	configurers ...func(*neo4j.TransactionConfig)) (any, error) {
	return s.execute(ctx, "executeWrite", work, s.raw.ExecuteWrite, configurers)
}

// execute runs one managed transaction under the chain, handing work the
// governed transaction handle in place of the driver's.
func (s *Session) execute(ctx context.Context, op string, work TransactionWork,
	raw func(context.Context, neo4j.ManagedTransactionWork, ...func(*neo4j.TransactionConfig)) (any, error),
	configurers []func(*neo4j.TransactionConfig)) (any, error) {
	return run(ctx, s.c, InTransaction, op, "", func(ctx context.Context) (any, error) {
		return raw(ctx, func(tx neo4j.ManagedTransaction) (any, error) {
			return work(&Transaction{raw: tx, c: s.c})
		}, configurers...)
	})
}

// BeginTransaction opens an explicit transaction with a governed BEGIN. The
// transaction's Run and Commit are governed; the driver does not retry an
// explicit transaction, so neither is the governance layer (see [OpKind]).
func (s *Session) BeginTransaction(ctx context.Context,
	configurers ...func(*neo4j.TransactionConfig)) (*ExplicitTransaction, error) {
	tx, err := run(ctx, s.c, InTransaction, "begin", "", func(ctx context.Context) (neo4j.ExplicitTransaction, error) {
		return s.raw.BeginTransaction(ctx, configurers...)
	})
	if err != nil {
		return nil, err
	}
	return &ExplicitTransaction{raw: tx, c: s.c}, nil
}

// Close closes the session. Ungoverned on purpose (see the type note).
func (s *Session) Close(ctx context.Context) error { return s.raw.Close(ctx) }

// runner is the one method both transaction kinds share.
type runner interface {
	Run(ctx context.Context, cypher string, params map[string]any) (neo4j.ResultWithContext, error)
}

// Transaction is the governed handle work receives inside a managed
// transaction (see [Session.ExecuteRead]). Its Run is a governed call that is
// never re-run by the governance layer: the statement belongs to a
// transaction the driver owns, and a retry inside it would not be the same
// transaction. Commit and rollback are the driver's business here —
// the managed transaction ends when work returns.
type Transaction struct {
	raw runner
	c   *Client
}

// Raw returns the underlying driver transaction; calls on it bypass
// governance.
func (t *Transaction) Raw() neo4j.ManagedTransaction { return t.raw.(neo4j.ManagedTransaction) }

// Run runs a statement inside the transaction and returns a governed result.
func (t *Transaction) Run(ctx context.Context, cypher string, params map[string]any) (*Result, error) {
	return newResult(ctx, t.c, InTransaction, "run", cypher, func(ctx context.Context) (neo4j.ResultWithContext, error) {
		return t.raw.Run(ctx, cypher, params)
	})
}

// explicitTransaction is the slice of neo4j.ExplicitTransaction the wrapper
// calls (named for the same reason as [session]).
type explicitTransaction interface {
	runner
	Commit(ctx context.Context) error
	Rollback(ctx context.Context) error
	Close(ctx context.Context) error
}

// ExplicitTransaction is the governed handle for a transaction the
// application begins and ends itself (see [Session.BeginTransaction]). Commit
// is a governed call; Rollback and Close are plain forwards — releasing a
// transaction must never be rejected by a breaker.
type ExplicitTransaction struct {
	raw explicitTransaction
	c   *Client
}

// Raw returns the underlying driver transaction; calls on it bypass
// governance.
func (t *ExplicitTransaction) Raw() neo4j.ExplicitTransaction {
	return t.raw.(neo4j.ExplicitTransaction)
}

// Run runs a statement inside the transaction and returns a governed result.
func (t *ExplicitTransaction) Run(ctx context.Context, cypher string, params map[string]any) (*Result, error) {
	return newResult(ctx, t.c, InTransaction, "run", cypher, func(ctx context.Context) (neo4j.ResultWithContext, error) {
		return t.raw.Run(ctx, cypher, params)
	})
}

// Commit commits the transaction with a governed COMMIT. Not re-run: a second
// COMMIT would be issued on a transaction that is already over.
func (t *ExplicitTransaction) Commit(ctx context.Context) error {
	_, err := run(ctx, t.c, InTransaction, "commit", "", func(ctx context.Context) (struct{}, error) {
		return struct{}{}, t.raw.Commit(ctx)
	})
	return err
}

// Rollback rolls the transaction back. Ungoverned on purpose (see the type
// note).
func (t *ExplicitTransaction) Rollback(ctx context.Context) error { return t.raw.Rollback(ctx) }

// Close rolls the transaction back if it is still open. Ungoverned on purpose.
func (t *ExplicitTransaction) Close(ctx context.Context) error { return t.raw.Close(ctx) }
