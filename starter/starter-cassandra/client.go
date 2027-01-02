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
// Close), and the factories for the guarded handles — statements (query.go)
// and batches (batch.go) — that run through their per-call chains. gocql
// exposes no reject-capable middleware, so the chain rides the guarded *Query
// wrapper every Client.Query/Client.Bind call returns — coverage of the normal
// statement path is transparent, no opt-in helper required.

package StarterCassandra

import (
	"context"

	"github.com/gocql/gocql"
	"go-spring.org/cloud/governance/capability/label"
	"go-spring.org/cloud/governance/dataplane/outbound"
	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	"go-spring.org/cloud/traffic"
)

// cassandraSystem is the value the family's db.system label carries for this
// backend — the family's shared vocabulary, not a per-file choice.
const cassandraSystem = "cassandra"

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
// gocql exposes more than the guarded statement path (session tuning,
// metadata). None of that promotes — the session is a private field — so each of
// those methods is delegated explicitly below; the session knobs and metadata
// are plain forwards. Batches are governed calls of their own, so they get a
// curated handle ([Batch]) rather than riding the raw session.
type Client struct {
	// session is the raw gocql session, reached only inside this package. It is
	// NOT exported: running statements through it would bypass the chain.
	session *gocql.Session

	// exec is the resilience executor protecting every call (statement and
	// batch), set by [NewClient] from the runtime, which is required to carry a
	// [resilience.Manager] — a client is never assembled without one. Held for
	// teardown only: the chains are per-call, so [Client.Close] closes the
	// executor and the session directly.
	exec chain.Executor

	// serviceLabel is the governance label the executor was built for; each
	// call's operation states it, so a layer outside the executor (the fault
	// layer) matches the same service.
	serviceLabel string

	// prop is the process traffic convention, taken from the runtime when the
	// client is built; each call's operation records its traffic class.
	prop traffic.Propagator

	// retryWrites is the instance's retry-writes opt-in: when set, Exec is
	// retried per policy even without [Query.Idempotent].
	retryWrites bool

	// queryWrap, when set, is installed over the default statement chain of
	// every statement this client creates (see [Client.SetQueryWrapper]).
	queryWrap func(InnerQuery) InnerQuery

	// batchWrap, when set, is installed over the default batch chain of every
	// batch this client creates (see [Client.SetBatchWrapper]).
	batchWrap func(InnerBatch) InnerBatch
}

// SetQueryWrapper installs wrap over the default statement chain of every
// statement the client creates from now on. wrap is handed the guarded layer
// and must return a layer that delegates down to it — a layer that cuts the
// call off would bypass the executor.
//
// Build-time only: call it after the driver has returned the client and before
// the client's first use. Changing it while calls are in flight is not safe.
func (o *Client) SetQueryWrapper(wrap func(InnerQuery) InnerQuery) { o.queryWrap = wrap }

// SetBatchWrapper installs wrap over the default batch chain of every batch the
// client creates from now on. wrap is handed the guarded layer and must return
// a layer that delegates down to it — a layer that cuts the call off would
// bypass the executor.
//
// Build-time only: call it after the driver has returned the client and before
// the client's first use. Changing it while calls are in flight is not safe.
func (o *Client) SetBatchWrapper(wrap func(InnerBatch) InnerBatch) { o.batchWrap = wrap }

// NewClient builds a complete Client — identity, governance and all — over a
// connected raw session. session must be ready for use — it is normally the
// Driver's product. The wrapper derives its service label from the connection
// config.
//
// runtime carries the container's facilities (see [outbound.Runtime]), and is
// applied HERE so a Client cannot exist half-assembled: there is no Init step,
// no later patching, and nothing the container has to remember to call. A
// hand-built client must supply a [outbound.Runtime] over a
// [resilience.Manager]: [outbound.Runtime.ExecutorFor] is required, so a
// nil runtime is a construction error — [outbound.Runtime.ExecutorFor]
// panics — never a graceful downgrade to an unprotected client.
//
// The executor is composed once, here; the label's pushed policy is still read
// by the resilience and fault layers on each Execute, so the call order relative
// to the runtime's wiring is irrelevant.
func NewClient(session *gocql.Session, cfg Config, runtime *outbound.Runtime) *Client {
	// The service label prefers the configured service name, then the first
	// contact point: a discovery-routed instance must keep one governance
	// identity across rolling endpoint changes, which the fixed name gives and
	// an address does not. Guard the index so a malformed Config degrades to
	// the bare prefix instead of panicking in the ctor.
	var host string
	if len(cfg.Hosts) > 0 {
		host = cfg.Hosts[0]
	}
	serviceLabel := label.ServiceLabel("cassandra", cfg.ServiceName, host)
	return &Client{
		session:      session,
		exec:         runtime.ExecutorFor("cassandra", serviceLabel, nil, cfg.TimeoutRetry),
		serviceLabel: serviceLabel,
		prop:         runtime.Traffic,
		retryWrites:  cfg.RetryWrites,
	}
}

// Query mirrors (*gocql.Session).Query but returns the curated [Query] handle
// instead of a raw *gocql.Query, so the normal statement path is transparently
// protected.
func (o *Client) Query(stmt string, values ...any) *Query {
	return o.query(o.session.Query(stmt, values...), stmt)
}

// Bind mirrors (*gocql.Session).Bind for the same reason as Query: bound
// statements get the same transparent chain.
func (o *Client) Bind(stmt string, b func(q *gocql.QueryInfo) ([]any, error)) *Query {
	return o.query(o.session.Bind(stmt, b), stmt)
}

// query builds a [Query] over one driver statement and wires its chain: the
// guarded layer over the raw tail, wrapped by the client's query wrapper when
// one is configured. The builder and the chain tail share the same [RawQuery]:
// the configurators mutate it and the tail executes it, so the dependency runs
// one way.
func (o *Client) query(raw *gocql.Query, stmt string) *Query {
	tail := NewRawQuery(raw)
	var chain InnerQuery = NewGuardQuery(tail, o.exec, o.serviceLabel, stmt, o.prop)
	if o.queryWrap != nil {
		chain = o.queryWrap(chain)
	}
	return &Query{state: tail, chain: chain, retryWrites: o.retryWrites}
}

// NewBatch creates a curated batch handle of the given type. Like a statement,
// a batch is one governed call: it runs under the same executor with the same
// declaration (op "batch", empty statement). See [Batch] for the curated
// surface.
//
// The chain is the guarded layer over the raw batch, with the client's batch
// wrapper ([Client.SetBatchWrapper]) applied over it when one is configured;
// the chain is private and cannot be replaced afterwards.
func (o *Client) NewBatch(typ gocql.BatchType) *Batch {
	tail := NewRawBatch(o.session, o.session.NewBatch(typ))
	var chain InnerBatch = NewGuardBatch(tail, o.exec, o.serviceLabel, o.prop)
	if o.batchWrap != nil {
		chain = o.batchWrap(chain)
	}
	return &Batch{state: tail, chain: chain}
}

// Exec executes a single statement synchronously through the guarded path: a
// convenience shortcut for Query(stmt, values...).Exec(ctx). It is never
// retried (use Query(stmt, values...).Idempotent(true).Exec(ctx) when the
// statement is idempotent). For iterators and paging use Query(...).Iter(ctx),
// which is guarded too.
func (o *Client) Exec(ctx context.Context, stmt string, values ...any) error {
	return o.Query(stmt, values...).Exec(ctx)
}

// Close releases the resilience executor and closes the session. It is the gs
// destroy method, and the one place the client touches the executor: the
// chains are per-call, so the executor's session-level release point lives
// here rather than in a layer. gocql's Close is idempotent, so calling Close
// twice is safe apart from the executor already being closed (best-effort).
func (o *Client) Close() error {
	_ = o.exec.Close()
	o.session.Close()
	return nil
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

// Closed reports whether the session has been closed.
func (o *Client) Closed() bool { return o.session.Closed() }

// KeyspaceMetadata returns the metadata for the named keyspace.
func (o *Client) KeyspaceMetadata(keyspace string) (*gocql.KeyspaceMetadata, error) {
	return o.session.KeyspaceMetadata(keyspace)
}
