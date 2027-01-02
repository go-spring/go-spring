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

// client.go is the governed surface of the MongoDB driver: Client, Database
// and Collection, each method placing its SDK call inside [run]. Nothing is
// embedded — an embedded *mongo.Client would promote the raw methods and
// bypass the chain — and the raw types stay reachable through Raw() for the
// sub-APIs this file does not wrap (indexes, search indexes, GridFS, change
// streams, Watch). Whatever goes through Raw() is neither governed nor
// observed.
//
// Why a wrapper at all: the driver exposes no per-command hook (its options
// carry only a CommandMonitor, which observes and cannot veto, and a Dialer,
// which is per connection), and its execution path is a closed graph of
// concrete types — so the only place a governance layer can sit is in front
// of each method. The graph is shallow and stable; this file is its wrapped
// subset, and [run] is the one seam they all share.

package StarterMongoDB

import (
	"context"
	"reflect"

	"go-spring.org/cloud/governance/capability/label"
	"go-spring.org/cloud/governance/dataplane/outbound"
	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
	"go-spring.org/log"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/netutil"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"go.mongodb.org/mongo-driver/v2/mongo/readpref"
)

// Client is the wrapper bean MongoDB clients are injected as: the governed
// entry into a deployment. Every command method here runs under the
// governance executor resolved at construction; navigation (Database) and
// session setup (UseSession, WithTransaction) send nothing and are plain
// forwards.
//
// Addressing is NOT per command here: a replica set's server selection is
// the driver's own, so the executor is built without a picker and endpoint
// selection rides the dial layer instead (see starter.go). [NewClient] is the
// only constructor.
type Client struct {
	// raw is the underlying driver client, reached only inside this package:
	// the chain's tail and the methods the wrapper does not cover.
	raw *mongo.Client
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

// NewClient wraps a connected raw client. raw must be ready for use — the
// dialer and discovery chain are installed on its options before Connect (see
// newClient). The runtime is required: [outbound.Runtime.ExecutorFor]
// panics without a resilience manager, so a client can never silently exist
// unprotected. The picker is left nil on purpose (see the type note).
func NewClient(raw *mongo.Client, cfg Config, runtime *outbound.Runtime) *Client {
	service := serviceLabel(cfg)
	return &Client{
		raw: raw,
		chain: NewGuardCall(NewRawCall(),
			runtime.ExecutorFor(mongodbSystem, service, nil, cfg.TimeoutRetry),
			service, runtime.Traffic, cfg.RetryWrites),
	}
}

// serviceLabel derives the governance label a rule, a breaker and the metrics
// all key on: the service name when the entry has one, else the URI.
func serviceLabel(c Config) string {
	return label.ServiceLabel("mongodb", c.ServiceName, netutil.RedactURL(c.URI))
}

// Raw returns the underlying driver client. Calls on it bypass governance and
// observability entirely.
func (c *Client) Raw() *mongo.Client { return c.raw }

// Database returns a handle for the named database. It sends nothing.
func (c *Client) Database(name string, opts ...options.Lister[options.DatabaseOptions]) *Database {
	return &Database{raw: c.raw.Database(name, opts...), c: c}
}

// Ping sends the hello command. The health probe does NOT come through here —
// it goes straight to the raw client so that a readiness check reflects the
// backend rather than the rate limiter (see HealthCheck).
func (c *Client) Ping(ctx context.Context, rp *readpref.ReadPref) error {
	_, err := run(ctx, c, ReadOp, "ping", "", func(ctx context.Context) (struct{}, error) {
		return struct{}{}, c.raw.Ping(ctx, rp)
	})
	return err
}

// ListDatabases runs the listDatabases command.
func (c *Client) ListDatabases(ctx context.Context, filter any, opts ...options.Lister[options.ListDatabasesOptions]) (mongo.ListDatabasesResult, error) {
	return run(ctx, c, ReadOp, "listDatabases", "", func(ctx context.Context) (mongo.ListDatabasesResult, error) {
		return c.raw.ListDatabases(ctx, filter, opts...)
	})
}

// ListDatabaseNames runs the listDatabases command and returns the names.
func (c *Client) ListDatabaseNames(ctx context.Context, filter any, opts ...options.Lister[options.ListDatabasesOptions]) ([]string, error) {
	return run(ctx, c, ReadOp, "listDatabases", "", func(ctx context.Context) ([]string, error) {
		return c.raw.ListDatabaseNames(ctx, filter, opts...)
	})
}

// BulkWrite runs a batch of writes across databases and collections as one
// governed call. A write: never re-run unless retry-writes is set.
func (c *Client) BulkWrite(ctx context.Context, writes []mongo.ClientBulkWrite, opts ...options.Lister[options.ClientBulkWriteOptions]) (*mongo.ClientBulkWriteResult, error) {
	return run(ctx, c, WriteOp, "bulkWrite", "", func(ctx context.Context) (*mongo.ClientBulkWriteResult, error) {
		return c.raw.BulkWrite(ctx, writes, opts...)
	})
}

// StartSession begins a server session. It sends nothing — the session is a
// local handle until the first command — and returns the raw session so it
// can be staged with mongo.WithSession. Commands run through the wrapper
// inside that ctx are governed as usual, with the transaction guard of [run]
// applying once a transaction is running on the session.
func (c *Client) StartSession(opts ...options.Lister[options.SessionOptions]) (*mongo.Session, error) {
	return c.raw.StartSession(opts...)
}

// UseSession runs fn with a session staged in its ctx. The session is
// obtained from the pool; the commands fn issues through the wrapper are
// governed and see the session.
func (c *Client) UseSession(ctx context.Context, fn func(context.Context) error) error {
	return c.raw.UseSession(ctx, fn)
}

// UseSessionWithOptions is [Client.UseSession] with explicit session options.
func (c *Client) UseSessionWithOptions(ctx context.Context, opts *options.SessionOptionsBuilder, fn func(context.Context) error) error {
	return c.raw.UseSessionWithOptions(ctx, opts, fn)
}

// WithTransaction runs fn inside a transaction on a pooled session, with the
// SDK's own retry of the whole callback on a transient error. The commands fn
// issues through the wrapper are governed but never re-run individually (see
// [run]); the transaction is the unit of retry here. The signature is the
// SDK's: fn returns the transaction's result, passed through as is.
func (c *Client) WithTransaction(ctx context.Context, fn func(context.Context) (any, error), opts ...options.Lister[options.TransactionOptions]) (any, error) {
	var out any
	err := c.raw.UseSession(ctx, func(sctx context.Context) error {
		res, err := mongo.SessionFromContext(sctx).WithTransaction(sctx, fn, opts...)
		out = res
		return err
	})
	return out, err
}

// Close releases the call chain (the guarded layer closes its executor) and
// disconnects the raw client. It is the gs destroy method.
func (c *Client) Close() error {
	_ = c.chain.Release()
	return c.raw.Disconnect(log.RootFields())
}

// Database is a governed handle for one database on a [Client].
type Database struct {
	raw *mongo.Database
	c   *Client
}

// Name returns the database name.
func (d *Database) Name() string { return d.raw.Name() }

// Client returns the client this database lives on.
func (d *Database) Client() *Client { return d.c }

// Raw returns the underlying driver database; calls on it bypass governance.
func (d *Database) Raw() *mongo.Database { return d.raw }

// Collection returns a governed handle for the named collection. It sends nothing.
func (d *Database) Collection(name string, opts ...options.Lister[options.CollectionOptions]) *Collection {
	return &Collection{raw: d.raw.Collection(name, opts...), client: d.c, db: d, ns: d.raw.Name() + "." + name}
}

// RunCommand runs an arbitrary command against the database. Unlike the SDK,
// which hides the failure inside the result, it returns the error alongside
// the result so a governance rejection is not mistaken for a nil result.
func (d *Database) RunCommand(ctx context.Context, runCommand any, opts ...options.Lister[options.RunCmdOptions]) (*mongo.SingleResult, error) {
	return run(ctx, d.c, ReadOp, "runCommand", d.raw.Name(), func(ctx context.Context) (*mongo.SingleResult, error) {
		sr := d.raw.RunCommand(ctx, runCommand, opts...)
		return sr, sr.Err()
	})
}

// RunCommandCursor runs a command and returns a governed cursor over its
// result batches.
func (d *Database) RunCommandCursor(ctx context.Context, runCommand any, opts ...options.Lister[options.RunCmdOptions]) (*Cursor, error) {
	return newCursor(ctx, d.c, ReadOp, "runCommand", d.raw.Name(), func(ctx context.Context) (*mongo.Cursor, error) {
		return d.raw.RunCommandCursor(ctx, runCommand, opts...)
	})
}

// Aggregate runs a database-level aggregation pipeline (currentOp, listLocalSessions, ...).
func (d *Database) Aggregate(ctx context.Context, pipeline any, opts ...options.Lister[options.AggregateOptions]) (*Cursor, error) {
	return newCursor(ctx, d.c, ReadOp, "aggregate", d.raw.Name(), func(ctx context.Context) (*mongo.Cursor, error) {
		return d.raw.Aggregate(ctx, pipeline, opts...)
	})
}

// ListCollections runs listCollections and returns a governed cursor.
func (d *Database) ListCollections(ctx context.Context, filter any, opts ...options.Lister[options.ListCollectionsOptions]) (*Cursor, error) {
	return newCursor(ctx, d.c, ReadOp, "listCollections", d.raw.Name(), func(ctx context.Context) (*mongo.Cursor, error) {
		return d.raw.ListCollections(ctx, filter, opts...)
	})
}

// ListCollectionNames runs listCollections and returns the names.
func (d *Database) ListCollectionNames(ctx context.Context, filter any, opts ...options.Lister[options.ListCollectionsOptions]) ([]string, error) {
	return run(ctx, d.c, ReadOp, "listCollections", d.raw.Name(), func(ctx context.Context) ([]string, error) {
		return d.raw.ListCollectionNames(ctx, filter, opts...)
	})
}

// ListCollectionSpecifications runs listCollections and returns the specifications.
func (d *Database) ListCollectionSpecifications(ctx context.Context, filter any, opts ...options.Lister[options.ListCollectionsOptions]) ([]mongo.CollectionSpecification, error) {
	return run(ctx, d.c, ReadOp, "listCollections", d.raw.Name(), func(ctx context.Context) ([]mongo.CollectionSpecification, error) {
		return d.raw.ListCollectionSpecifications(ctx, filter, opts...)
	})
}

// CreateCollection runs the create command. A write.
func (d *Database) CreateCollection(ctx context.Context, name string, opts ...options.Lister[options.CreateCollectionOptions]) error {
	_, err := run(ctx, d.c, WriteOp, "create", d.raw.Name(), func(ctx context.Context) (struct{}, error) {
		return struct{}{}, d.raw.CreateCollection(ctx, name, opts...)
	})
	return err
}

// CreateView runs the create command for a view. A write.
func (d *Database) CreateView(ctx context.Context, viewName, viewOn string, pipeline any, opts ...options.Lister[options.CreateViewOptions]) error {
	_, err := run(ctx, d.c, WriteOp, "create", d.raw.Name(), func(ctx context.Context) (struct{}, error) {
		return struct{}{}, d.raw.CreateView(ctx, viewName, viewOn, pipeline, opts...)
	})
	return err
}

// Drop runs the dropDatabase command. A write.
func (d *Database) Drop(ctx context.Context) error {
	_, err := run(ctx, d.c, WriteOp, "drop", d.raw.Name(), func(ctx context.Context) (struct{}, error) {
		return struct{}{}, d.raw.Drop(ctx)
	})
	return err
}

// Collection is a governed handle for one collection. The methods that return
// a result holder (FindOne, FindOneAnd*, Distinct) return the holder's error
// alongside it — the SDK keeps the failure inside the holder, where the chain
// could not see it and a breaker would count a failed command as a success.
type Collection struct {
	raw    *mongo.Collection
	client *Client
	db     *Database
	ns     string
}

// Name returns the collection name.
func (c *Collection) Name() string { return c.raw.Name() }

// Database returns the database the collection lives in.
func (c *Collection) Database() *Database { return c.db }

// Raw returns the underlying driver collection; calls on it bypass governance.
// Indexes, SearchIndexes, Watch and the session-taking variants of every
// method are reached through here.
func (c *Collection) Raw() *mongo.Collection { return c.raw }

// BulkWrite runs the models as batches of writes under one governed call. A write.
func (c *Collection) BulkWrite(ctx context.Context, models []mongo.WriteModel, opts ...options.Lister[options.BulkWriteOptions]) (*mongo.BulkWriteResult, error) {
	return run(ctx, c.client, WriteOp, "bulkWrite", c.ns, func(ctx context.Context) (*mongo.BulkWriteResult, error) {
		return c.raw.BulkWrite(ctx, models, opts...)
	})
}

// InsertOne runs the insert command for one document. A write.
func (c *Collection) InsertOne(ctx context.Context, document any, opts ...options.Lister[options.InsertOneOptions]) (*mongo.InsertOneResult, error) {
	return run(ctx, c.client, WriteOp, "insert", c.ns, func(ctx context.Context) (*mongo.InsertOneResult, error) {
		return c.raw.InsertOne(ctx, document, opts...)
	})
}

// InsertMany runs the insert command for several documents. A write.
func (c *Collection) InsertMany(ctx context.Context, documents any, opts ...options.Lister[options.InsertManyOptions]) (*mongo.InsertManyResult, error) {
	return run(ctx, c.client, WriteOp, "insert", c.ns, func(ctx context.Context) (*mongo.InsertManyResult, error) {
		return c.raw.InsertMany(ctx, documents, opts...)
	})
}

// DeleteOne runs the delete command with limit 1. A write.
func (c *Collection) DeleteOne(ctx context.Context, filter any, opts ...options.Lister[options.DeleteOneOptions]) (*mongo.DeleteResult, error) {
	return run(ctx, c.client, WriteOp, "delete", c.ns, func(ctx context.Context) (*mongo.DeleteResult, error) {
		return c.raw.DeleteOne(ctx, filter, opts...)
	})
}

// DeleteMany runs the delete command with limit 0. A write.
func (c *Collection) DeleteMany(ctx context.Context, filter any, opts ...options.Lister[options.DeleteManyOptions]) (*mongo.DeleteResult, error) {
	return run(ctx, c.client, WriteOp, "delete", c.ns, func(ctx context.Context) (*mongo.DeleteResult, error) {
		return c.raw.DeleteMany(ctx, filter, opts...)
	})
}

// UpdateByID runs the update command for the document with the given _id. A write.
func (c *Collection) UpdateByID(ctx context.Context, id, update any, opts ...options.Lister[options.UpdateOneOptions]) (*mongo.UpdateResult, error) {
	return run(ctx, c.client, WriteOp, "update", c.ns, func(ctx context.Context) (*mongo.UpdateResult, error) {
		return c.raw.UpdateByID(ctx, id, update, opts...)
	})
}

// UpdateOne runs the update command with multi=false. A write.
func (c *Collection) UpdateOne(ctx context.Context, filter, update any, opts ...options.Lister[options.UpdateOneOptions]) (*mongo.UpdateResult, error) {
	return run(ctx, c.client, WriteOp, "update", c.ns, func(ctx context.Context) (*mongo.UpdateResult, error) {
		return c.raw.UpdateOne(ctx, filter, update, opts...)
	})
}

// UpdateMany runs the update command with multi=true. A write.
func (c *Collection) UpdateMany(ctx context.Context, filter, update any, opts ...options.Lister[options.UpdateManyOptions]) (*mongo.UpdateResult, error) {
	return run(ctx, c.client, WriteOp, "update", c.ns, func(ctx context.Context) (*mongo.UpdateResult, error) {
		return c.raw.UpdateMany(ctx, filter, update, opts...)
	})
}

// ReplaceOne runs the update command with a replacement document. A write.
func (c *Collection) ReplaceOne(ctx context.Context, filter, replacement any, opts ...options.Lister[options.ReplaceOptions]) (*mongo.UpdateResult, error) {
	return run(ctx, c.client, WriteOp, "update", c.ns, func(ctx context.Context) (*mongo.UpdateResult, error) {
		return c.raw.ReplaceOne(ctx, filter, replacement, opts...)
	})
}

// FindOneAndDelete runs the findAndModify command and deletes one document. A write.
func (c *Collection) FindOneAndDelete(ctx context.Context, filter any, opts ...options.Lister[options.FindOneAndDeleteOptions]) (*mongo.SingleResult, error) {
	return run(ctx, c.client, WriteOp, "findAndModify", c.ns, func(ctx context.Context) (*mongo.SingleResult, error) {
		sr := c.raw.FindOneAndDelete(ctx, filter, opts...)
		return sr, sr.Err()
	})
}

// FindOneAndReplace runs the findAndModify command and replaces one document. A write.
func (c *Collection) FindOneAndReplace(ctx context.Context, filter, replacement any, opts ...options.Lister[options.FindOneAndReplaceOptions]) (*mongo.SingleResult, error) {
	return run(ctx, c.client, WriteOp, "findAndModify", c.ns, func(ctx context.Context) (*mongo.SingleResult, error) {
		sr := c.raw.FindOneAndReplace(ctx, filter, replacement, opts...)
		return sr, sr.Err()
	})
}

// FindOneAndUpdate runs the findAndModify command and updates one document. A write.
func (c *Collection) FindOneAndUpdate(ctx context.Context, filter, update any, opts ...options.Lister[options.FindOneAndUpdateOptions]) (*mongo.SingleResult, error) {
	return run(ctx, c.client, WriteOp, "findAndModify", c.ns, func(ctx context.Context) (*mongo.SingleResult, error) {
		sr := c.raw.FindOneAndUpdate(ctx, filter, update, opts...)
		return sr, sr.Err()
	})
}

// Aggregate runs the aggregate command and returns a governed cursor whose
// getMore batches are governed calls too.
func (c *Collection) Aggregate(ctx context.Context, pipeline any, opts ...options.Lister[options.AggregateOptions]) (*Cursor, error) {
	return newCursor(ctx, c.client, ReadOp, "aggregate", c.ns, func(ctx context.Context) (*mongo.Cursor, error) {
		return c.raw.Aggregate(ctx, pipeline, opts...)
	})
}

// CountDocuments runs the count command with a filter.
func (c *Collection) CountDocuments(ctx context.Context, filter any, opts ...options.Lister[options.CountOptions]) (int64, error) {
	return run(ctx, c.client, ReadOp, "count", c.ns, func(ctx context.Context) (int64, error) {
		return c.raw.CountDocuments(ctx, filter, opts...)
	})
}

// EstimatedDocumentCount runs the count command without a filter, over the
// collection's metadata.
func (c *Collection) EstimatedDocumentCount(ctx context.Context, opts ...options.Lister[options.EstimatedDocumentCountOptions]) (int64, error) {
	return run(ctx, c.client, ReadOp, "count", c.ns, func(ctx context.Context) (int64, error) {
		return c.raw.EstimatedDocumentCount(ctx, opts...)
	})
}

// Distinct runs the distinct command. The result's error is returned alongside it.
func (c *Collection) Distinct(ctx context.Context, fieldName string, filter any, opts ...options.Lister[options.DistinctOptions]) (*mongo.DistinctResult, error) {
	return run(ctx, c.client, ReadOp, "distinct", c.ns, func(ctx context.Context) (*mongo.DistinctResult, error) {
		dr := c.raw.Distinct(ctx, fieldName, filter, opts...)
		return dr, dr.Err()
	})
}

// Find runs the find command and returns a governed cursor.
func (c *Collection) Find(ctx context.Context, filter any, opts ...options.Lister[options.FindOptions]) (*Cursor, error) {
	return newCursor(ctx, c.client, ReadOp, "find", c.ns, func(ctx context.Context) (*mongo.Cursor, error) {
		return c.raw.Find(ctx, filter, opts...)
	})
}

// FindOne runs the find command with limit 1. The command runs here, not on
// Decode; the result's error (mongo.ErrNoDocuments included) is returned
// alongside it.
func (c *Collection) FindOne(ctx context.Context, filter any, opts ...options.Lister[options.FindOneOptions]) (*mongo.SingleResult, error) {
	return run(ctx, c.client, ReadOp, "find", c.ns, func(ctx context.Context) (*mongo.SingleResult, error) {
		sr := c.raw.FindOne(ctx, filter, opts...)
		return sr, sr.Err()
	})
}

// Drop runs the drop command. A write.
func (c *Collection) Drop(ctx context.Context, opts ...options.Lister[options.DropCollectionOptions]) error {
	_, err := run(ctx, c.client, WriteOp, "drop", c.ns, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, c.raw.Drop(ctx, opts...)
	})
	return err
}

// newCursor runs the opening command and wraps the cursor it returns so the
// getMore calls that follow are governed as well.
func newCursor(ctx context.Context, c *Client, k OpKind, op, ns string,
	open func(context.Context) (*mongo.Cursor, error)) (*Cursor, error) {
	raw, err := run(ctx, c, k, op, ns, open)
	if err != nil {
		return nil, err
	}
	return &Cursor{raw: raw, c: c, ns: ns}, nil
}

// Cursor is a governed cursor: each Next/TryNext is a getMore command under
// the chain, with the same timeout, breaker and limiter as the opening
// command. Decode, Err and the batch helpers send nothing and are plain
// forwards. Close is a plain forward too — releasing a cursor must never be
// rejected by a breaker that has opened underneath it.
type Cursor struct {
	raw *mongo.Cursor
	c   *Client
	ns  string
	// err is the first error seen by Next/TryNext, which cannot return one
	// directly; Err reports it before falling back to the driver cursor.
	err error
}

// Next fetches the next document, running a getMore when the current batch
// is spent. It returns false at the end of the result set or on error; call
// Err to tell them apart. Never re-run: the SDK puts a cursor that failed
// into an error state, so a retry round would only read the same error again
// while costing a round of breaker evidence and retry budget — the guard is
// the timeout, the breaker and the limiter.
func (cur *Cursor) Next(ctx context.Context) bool {
	ctx = resilience.NoRetry(ctx)
	ok, err := run(ctx, cur.c, ReadOp, "getMore", cur.ns, func(ctx context.Context) (bool, error) {
		ok := cur.raw.Next(ctx)
		return ok, cur.raw.Err()
	})
	if err != nil && cur.err == nil {
		cur.err = err
	}
	return ok
}

// TryNext fetches the next document if one is buffered, without blocking for
// a server round trip; it runs a getMore only when the driver chooses to. Not
// re-run, for the reason [Cursor.Next] gives.
func (cur *Cursor) TryNext(ctx context.Context) bool {
	ctx = resilience.NoRetry(ctx)
	ok, err := run(ctx, cur.c, ReadOp, "getMore", cur.ns, func(ctx context.Context) (bool, error) {
		ok := cur.raw.TryNext(ctx)
		return ok, cur.raw.Err()
	})
	if err != nil && cur.err == nil {
		cur.err = err
	}
	return ok
}

// All decodes every remaining document into results (a pointer to a slice)
// through [Cursor.Next], so the whole iteration is governed batch by batch,
// and closes the cursor. results ends up holding exactly the decoded
// documents: whatever it held before is dropped.
func (cur *Cursor) All(ctx context.Context, results any) error {
	defer func() { _ = cur.Close(ctx) }()
	rv := reflect.ValueOf(results)
	if rv.Kind() != reflect.Pointer || rv.Elem().Kind() != reflect.Slice {
		return errutil.Explain(nil, "results must be a pointer to a slice, got %T", results)
	}
	// The slice starts over from zero, as the driver's own All does: whatever
	// the caller passed in is replaced, and spare capacity is reused.
	sv := rv.Elem().Slice(0, 0)
	elemType := sv.Type().Elem()
	for cur.Next(ctx) {
		ev := reflect.New(elemType)
		if err := cur.raw.Decode(ev.Interface()); err != nil {
			return err
		}
		sv = reflect.Append(sv, ev.Elem())
	}
	rv.Elem().Set(sv)
	return cur.Err()
}

// Decode decodes the current document into val.
func (cur *Cursor) Decode(val any) error { return cur.raw.Decode(val) }

// Current returns the current document as raw BSON.
func (cur *Cursor) Current() bson.Raw { return cur.raw.Current }

// Err returns the first error seen, if any: a governance refusal (circuit
// open, rate limited) that stopped Next/TryNext before reaching the driver, or
// else the driver cursor's own error.
func (cur *Cursor) Err() error {
	if cur.err != nil {
		return cur.err
	}
	return cur.raw.Err()
}

// Close closes the cursor. Idempotent; it sends killCursors when documents
// remain, ungoverned on purpose (see the type note).
func (cur *Cursor) Close(ctx context.Context) error { return cur.raw.Close(ctx) }

// RemainingBatchLength returns the number of buffered documents.
func (cur *Cursor) RemainingBatchLength() int { return cur.raw.RemainingBatchLength() }

// ID returns the server-side cursor id.
func (cur *Cursor) ID() int64 { return cur.raw.ID() }

// Raw returns the underlying driver cursor; calls on it bypass governance.
func (cur *Cursor) Raw() *mongo.Cursor { return cur.raw }
