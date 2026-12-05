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

// client.go is the "resource entity" concept of this starter: the Client
// wrapper Cassandra sessions are injected as, its lifecycle (construction/
// Close), and the statement builders that run through per-query chains
// (query.go). gocql exposes no reject-capable middleware, so the chain rides
// the guarded *Query wrapper every Client.Query/Client.Bind call returns —
// coverage of the normal statement path is transparent, no opt-in helper
// required.

package StarterCassandra

import (
	"context"

	"github.com/gocql/gocql"
	"go-spring.org/cloud/governance"
	"go-spring.org/cloud/governance/capability/label"
	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	"go-spring.org/cloud/traffic"
)

// Client is the wrapper bean Cassandra sessions are injected as. It holds the
// raw *gocql.Session privately — running statements through it would bypass the
// chains — plus what every per-query chain is assembled around. [NewClient] is
// the only way to build a Client, so a client can never exist without its
// identity.
//
// The type is exported because gocql offers no
// reject-capable hook/plugin point, so the only way to observe and protect
// per-statement traffic is to hold the wrapper itself. Apps therefore inject
// *Client rather than *gocql.Session. [Driver.CreateClient] returns this type
// too, so a custom driver works with the same type the ecosystem sees.
//
// gocql exposes more than the guarded statement path (session tuning, batches,
// metadata). None of that promotes — the session is a private field — so each of
// those methods is delegated explicitly below; batches ride the executor like
// statements do, the session knobs and metadata are plain forwards.
type Client struct {
	// session is the raw gocql session, reached only inside this package. It is
	// NOT exported: running statements through it would bypass the chain.
	session *gocql.Session

	// exec is the resilience executor protecting every statement, set by
	// [NewClient] from the runtime, which is required to carry a
	// [resilience.Manager] — a client is never assembled without one. Held for
	// teardown only: the chains are per-query, so there is no session-level
	// chain head whose Release could close it — [Client.Close] is that release
	// point.
	exec chain.Executor

	// serviceLabel is the governance label the executor was built for; each
	// query's operation states it, so a layer outside the executor (the fault
	// layer) matches the same service.
	serviceLabel string

	// prop is the process traffic convention, taken from the runtime when the
	// client is built; each call's operation records its traffic class.
	prop traffic.Propagator
}

// NewClient builds a complete Client — identity, governance and all — over a
// connected raw session. session must be ready for use — it is normally the
// Driver's product. The wrapper derives its service label from the connection
// config.
//
// center carries the container's facilities (see [governance.Runtime]), and is
// applied HERE so a Client cannot exist half-assembled: there is no Init step,
// no later patching, and nothing the container has to remember to call. A
// hand-built client must supply a [governance.Runtime] over a
// [resilience.Manager]: [governance.Runtime.ResilienceClient] is required, so a nil
// center is a construction error — [governance.Runtime.ExecutorFor] panics —
// never a graceful downgrade to an unprotected client.
//
// Runtime.ExecutorFor resolves the executor lazily, on each
// Execute, so the call order relative to the center's wiring is
// irrelevant.
func NewClient(session *gocql.Session, cfg Config, runtime *governance.Runtime) *Client {
	// The service label prefers the first contact point. Guard the index so a
	// malformed Config (empty hosts, which the value:"${hosts}" expr is meant to
	// reject) degrades to the bare prefix instead of panicking in the ctor.
	var host string
	if len(cfg.Hosts) > 0 {
		host = cfg.Hosts[0]
	}
	serviceLabel := label.ServiceLabel("cassandra", host)
	return &Client{
		session:      session,
		exec:         runtime.ExecutorFor("cassandra", serviceLabel, nil, cfg.TimeoutRetry),
		serviceLabel: serviceLabel,
		prop:         runtime.Traffic,
	}
}

// Close releases the resilience executor and closes the session. It is the gs
// destroy method, and the one place the client touches the executor: the
// chains are per-query, so the executor's session-level release point lives
// here rather than in a layer. gocql's Close is idempotent, so calling Close
// twice is safe apart from the executor already being closed (best-effort).
func (o *Client) Close() error {
	if o.exec != nil {
		_ = o.exec.Close()
	}
	o.session.Close()
	return nil
}

// Query mirrors (*gocql.Session).Query but returns a guarded wrapper instead
// of a raw *gocql.Query, so the normal statement path is transparently
// protected; the wrapper forwards the configurators, so chaining stays on it.
func (o *Client) Query(stmt string, values ...any) *Query {
	q := &Query{raw: o.session.Query(stmt, values...), stmt: stmt}
	q.InnerQuery = o.chain(q)
	return q
}

// Bind mirrors (*gocql.Session).Bind for the same reason as Query: bound
// statements get the same transparent chain.
func (o *Client) Bind(stmt string, b func(q *gocql.QueryInfo) ([]any, error)) *Query {
	q := &Query{raw: o.session.Bind(stmt, b), stmt: stmt}
	q.InnerQuery = o.chain(q)
	return q
}

// chain assembles one query's chain: the guarded layer (identity + governance)
// over the query's own raw adapter.
func (o *Client) chain(q *Query) InnerQuery {
	return NewGuardQuery(NewRawQuery(q), o.exec, o.serviceLabel, q.stmt, o.prop)
}

// Exec executes a statement synchronously through the guarded path. It is a
// thin alias over the guarded Query wrapper (kept for callers written against
// the earlier opt-in helper); Query(...).Exec() is the same call. For iterators
// and paging use Query(...).Iter(), which is guarded too.
func (o *Client) Exec(ctx context.Context, stmt string, values ...any) error {
	return o.Query(stmt, values...).WithContext(ctx).Exec()
}

// --- Explicit delegation of the raw session's remaining methods ---
//
// The raw session is no longer embedded, so nothing is promoted: a caller that
// used a *gocql.Session method through the wrapper would otherwise lose it when
// the wrapper became a Client. Each method below is a verbatim pass-through,
// preserving the pre-wrapper behavior (these are session-level knobs and
// metadata — nothing that reaches the cluster on the caller's behalf).

// AwaitSchemaAgreement waits for schema agreement across the cluster.
func (o *Client) AwaitSchemaAgreement(ctx context.Context) error {
	return o.session.AwaitSchemaAgreement(ctx)
}

// SetConsistency sets the default consistency level for the session.
func (o *Client) SetConsistency(cons gocql.Consistency) { o.session.SetConsistency(cons) }

// SetPageSize sets the default page size for queries on the session.
func (o *Client) SetPageSize(n int) { o.session.SetPageSize(n) }

// SetPrefetch sets the default prefetch (fraction of the page size) for the
// session.
func (o *Client) SetPrefetch(p float64) { o.session.SetPrefetch(p) }

// SetTrace sets the tracer the session reports query traces to.
func (o *Client) SetTrace(trace gocql.Tracer) { o.session.SetTrace(trace) }

// Closed reports whether the session has been closed.
func (o *Client) Closed() bool { return o.session.Closed() }

// KeyspaceMetadata returns the metadata for the named keyspace.
func (o *Client) KeyspaceMetadata(keyspace string) (*gocql.KeyspaceMetadata, error) {
	return o.session.KeyspaceMetadata(keyspace)
}

// --- Batches ---
//
// A batch is one governed call, like a statement: gocql's signatures carry no
// ctx (the batch holds its own, see Batch.WithContext), so the executor's
// per-round context is staged on a shallow copy of the batch before it runs.
// The identity is op "batch" with an empty statement — a batch is several
// statements and gocql does not expose them, so there is no single text to
// declare. Scans on the iterator ExecuteBatchCAS returns are not additionally
// guarded (the same statement-level fidelity as [Query.Iter]). Rejection
// never reaches the cluster; a CAS batch that was not applied comes back as
// applied=false with a nil error, as in gocql.

// NewBatch creates a new batch of the given type.
func (o *Client) NewBatch(typ gocql.BatchType) *gocql.Batch { return o.session.NewBatch(typ) }

// runBatch runs one batch call under o's executor, handing fn the batch with
// the round's context staged.
func runBatch[T any](o *Client, batch *gocql.Batch,
	fn func(context.Context, *gocql.Batch) (T, error)) (T, error) {
	ctx := batch.Context()
	op := operation(ctx, o.prop, "batch", "")
	op.Service = o.serviceLabel
	return chain.Run(ctx, o.exec, op, func(ctx context.Context, _ chain.Peer) (T, error) {
		return fn(ctx, batch.WithContext(ctx))
	}, queryOptions...)
}

// ExecuteBatch executes a batch, atomically by default.
func (o *Client) ExecuteBatch(batch *gocql.Batch) error {
	_, err := runBatch(o, batch, func(ctx context.Context, b *gocql.Batch) (struct{}, error) {
		return struct{}{}, o.session.ExecuteBatch(b)
	})
	return err
}

// ExecuteBatchCAS executes a batch as a light-weight transaction, returning
// whether it was applied and the result iterator (nil when rejected).
func (o *Client) ExecuteBatchCAS(batch *gocql.Batch, dest ...any) (applied bool, iter *gocql.Iter, err error) {
	_, err = runBatch(o, batch, func(ctx context.Context, b *gocql.Batch) (struct{}, error) {
		applied, iter, err = o.session.ExecuteBatchCAS(b, dest...)
		return struct{}{}, err
	})
	return applied, iter, err
}

// MapExecuteBatchCAS executes a batch as a light-weight transaction, scanning
// the first row into dest. It returns the result iterator (nil when
// rejected); the applied flag lands in dest as gocql's own method does.
func (o *Client) MapExecuteBatchCAS(batch *gocql.Batch, dest map[string]any) (applied bool, iter *gocql.Iter, err error) {
	_, err = runBatch(o, batch, func(ctx context.Context, b *gocql.Batch) (struct{}, error) {
		applied, iter, err = o.session.MapExecuteBatchCAS(b, dest)
		return struct{}{}, err
	})
	return applied, iter, err
}
