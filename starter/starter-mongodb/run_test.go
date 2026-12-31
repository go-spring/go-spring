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

package StarterMongoDB

import (
	"context"
	"errors"
	"testing"

	"go-spring.org/cloud/governance/capability/matcher"
	"go-spring.org/cloud/governance/capability/ratelimit"
	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
	"go-spring.org/cloud/traffic"
	"go-spring.org/stdlib/testing/assert"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// captureExec records the operation and the ctx a call arrives with, then
// runs it. It is the seam fake for [run]: what the executor is handed, not
// what the chain does with it.
type captureExec struct {
	ops []chain.Operation
}

func (e *captureExec) Execute(ctx context.Context, op chain.Operation, _ *chain.Recorder, fn chain.RoundFunc) error {
	e.ops = append(e.ops, op)
	return fn(ctx, new(chain.Round))
}

func (e *captureExec) Close() error { return nil }

// passExec is the seam fake for a governance-off executor. Production always
// hands the guarded layer a real executor, so a test that wants no governance
// gives it one that changes nothing.
type passExec struct{}

func (passExec) Execute(ctx context.Context, _ chain.Operation, _ *chain.Recorder, fn chain.RoundFunc) error {
	return fn(ctx, new(chain.Round))
}

func (passExec) Close() error { return nil }

var testProp = traffic.NewDefaultPropagator(traffic.DefaultBinding())

// newRetryManager builds a resilience manager whose "svc" rule retries
// twice, so a retriable error runs fn three times.
func newRetryManager(t *testing.T) *resilience.Manager {
	t.Helper()
	fact, err := ratelimit.NewFactory([]ratelimit.Provider{ratelimit.NewLocalProvider()})
	assert.Error(t, err).Nil()
	m, err := resilience.NewManager(fact)
	assert.Error(t, err).Nil()
	assert.Error(t, m.ApplyTimeoutRetry(resilience.TimeoutRetrySettings{Services: []resilience.TimeoutRetryService{{
		Service: "svc",
		Rules: []resilience.TimeoutRetryRule{{
			ActionMatch:  matcher.ActionMatch{Exact: matcher.ServiceScopeAction},
			TimeoutRetry: resilience.TimeoutRetry{Retry: resilience.Retry{MaxRetries: 2}},
		}},
	}}})).Nil()
	return m
}

// netErr satisfies net.Error, the one class the chain retries by default.
type netErr struct{}

func (netErr) Error() string   { return "connection reset" }
func (netErr) Timeout() bool   { return false }
func (netErr) Temporary() bool { return true }

// failing is an fn that counts its runs and fails with a transport error.
func failing(calls *int) func(context.Context) (int, error) {
	return func(context.Context) (int, error) {
		*calls++
		return 0, netErr{}
	}
}

// offlineClient builds a raw client against an unreachable address. It is
// used only for session bookkeeping (StartSession and StartTransaction touch
// no network); nothing here ever sends a command.
func offlineClient(t *testing.T) *mongo.Client {
	t.Helper()
	raw, err := mongo.Connect(options.Client().ApplyURI("mongodb://127.0.0.1:1/?connectTimeoutMS=50&serverSelectionTimeoutMS=50"))
	assert.Error(t, err).Nil()
	t.Cleanup(func() { _ = raw.Disconnect(context.Background()) })
	return raw
}

// TestRunPassThrough proves the zero-config stance: a Client whose executor
// passes calls through (governance off) runs fn unchanged.
func TestRunPassThrough(t *testing.T) {
	c := &Client{chain: NewGuardCall(NewRawCall(), passExec{}, "", testProp, false)}
	got, err := run(context.Background(), c, ReadOp, "find", "test.kv", func(context.Context) (int, error) {
		return 7, nil
	})
	assert.Error(t, err).Nil()
	assert.Number(t, got).Equal(7)
}

// TestRunDeclaresOperation pins what run hands the executor: the service
// label, the system word, the command name as the operation, the namespace
// as the statement on the span and the log (not the metric — a namespace is
// an open set), and the access-log tag.
func TestRunDeclaresOperation(t *testing.T) {
	e := &captureExec{}
	c := &Client{chain: NewGuardCall(NewRawCall(), e, "mongodb:test", testProp, false)}
	_, err := run(context.Background(), c, ReadOp, "find", "test.kv", func(context.Context) (int, error) {
		return 0, nil
	})
	assert.Error(t, err).Nil()
	assert.Number(t, len(e.ops)).Equal(1)
	op := e.ops[0]
	assert.String(t, op.Service).Equal("mongodb:test")
	assert.String(t, op.Request.System).Equal("mongodb")
	assert.String(t, op.Request.Action).Equal("find")
	assert.Number(t, len(op.Observe.Metric.Attrs)).Equal(2) // db.system, db.operation
	assert.Number(t, len(op.Observe.Span.Attrs)).Equal(3)   // + db.statement
	assert.Number(t, len(op.Observe.Log.Fields)).Equal(3)   // + db.statement
	assert.That(t, op.Observe.Log.Tag != nil).True()
}

// TestRunDeclaresOperationWithoutStatement covers the client-level commands
// (ping, listDatabases): no namespace, so no db.statement anywhere.
func TestRunDeclaresOperationWithoutStatement(t *testing.T) {
	e := &captureExec{}
	c := &Client{chain: NewGuardCall(NewRawCall(), e, "mongodb:test", testProp, false)}
	_, err := run(context.Background(), c, ReadOp, "ping", "", func(context.Context) (int, error) {
		return 0, nil
	})
	assert.Error(t, err).Nil()
	assert.Number(t, len(e.ops[0].Observe.Span.Attrs)).Equal(2)
}

// TestRunReadRetries: a read under a retry rule with a transport error runs
// the configured number of times.
func TestRunReadRetries(t *testing.T) {
	c := &Client{chain: NewGuardCall(NewRawCall(), newRetryManager(t).Wrap("svc", nil, resilience.TimeoutRetry{}), "svc", testProp, false)}
	var calls int
	_, err := run(context.Background(), c, ReadOp, "find", "test.kv", failing(&calls))
	assert.Error(t, err).NotNil()
	assert.Number(t, calls).Equal(3)
}

// TestRunWriteIsNotRetried is contract 1: a write never re-runs under the
// governance layer, whatever the retry rule says — an insert whose reply was
// lost would otherwise land twice (see opKind).
func TestRunWriteIsNotRetried(t *testing.T) {
	c := &Client{chain: NewGuardCall(NewRawCall(), newRetryManager(t).Wrap("svc", nil, resilience.TimeoutRetry{}), "svc", testProp, false)}
	var calls int
	_, err := run(context.Background(), c, WriteOp, "insert", "test.kv", failing(&calls))
	assert.Error(t, err).NotNil()
	assert.Number(t, calls).Equal(1)
}

// callLayer rewrites the operation name on its way down — the wrap protocol.
type callLayer struct{ InnerCall }

func (l callLayer) Run(ctx context.Context, kind OpKind, op, ns string, fn func(context.Context) error) error {
	return l.InnerCall.Run(ctx, kind, op+"-wrapped", ns, fn)
}

// TestCallWrapperApplies pins the client-level hook: a layer installed with
// SetCallWrapper sees every wrapped call and can rewrite what the guarded layer
// declares.
func TestCallWrapperApplies(t *testing.T) {
	e := &captureExec{}
	c := &Client{chain: NewGuardCall(NewRawCall(), e, "svc", testProp, false)}
	c.SetCallWrapper(func(head InnerCall) InnerCall { return callLayer{InnerCall: head} })

	_, err := run(context.Background(), c, ReadOp, "find", "ns", func(context.Context) (int, error) { return 0, nil })
	assert.Error(t, err).Nil()
	assert.String(t, e.ops[0].Request.Action).Equal("find-wrapped")
}

// TestRunRetryWritesOptIn: the retry-writes switch lifts the guard; the
// configurer owns idempotency from there.
func TestRunRetryWritesOptIn(t *testing.T) {
	c := &Client{chain: NewGuardCall(NewRawCall(),
		newRetryManager(t).Wrap("svc", nil, resilience.TimeoutRetry{}), "svc", testProp, true)}
	var calls int
	_, err := run(context.Background(), c, WriteOp, "insert", "test.kv", failing(&calls))
	assert.Error(t, err).NotNil()
	assert.Number(t, calls).Equal(3)
}

// TestRunInTransactionIsNotRetried is contract 2: inside a transaction even
// a read runs once — the SDK re-runs the whole transaction callback itself,
// so a governance retry inside it would interleave with that.
func TestRunInTransactionIsNotRetried(t *testing.T) {
	c := &Client{chain: NewGuardCall(NewRawCall(), newRetryManager(t).Wrap("svc", nil, resilience.TimeoutRetry{}), "svc", testProp, false)}
	raw := offlineClient(t)
	sess, err := raw.StartSession()
	assert.Error(t, err).Nil()
	t.Cleanup(func() { sess.EndSession(context.Background()) })
	assert.Error(t, sess.StartTransaction()).Nil()

	var calls int
	err = mongo.WithSession(context.Background(), sess, func(ctx context.Context) error {
		_, err := run(ctx, c, ReadOp, "find", "test.kv", failing(&calls))
		return err
	})
	assert.Error(t, err).NotNil()
	assert.Number(t, calls).Equal(1)
}

// TestRunOutsideTransactionStillRetries: a session without a running
// transaction (causal consistency only) leaves the read policy alone.
func TestRunOutsideTransactionStillRetries(t *testing.T) {
	c := &Client{chain: NewGuardCall(NewRawCall(), newRetryManager(t).Wrap("svc", nil, resilience.TimeoutRetry{}), "svc", testProp, false)}
	raw := offlineClient(t)
	sess, err := raw.StartSession()
	assert.Error(t, err).Nil()
	t.Cleanup(func() { sess.EndSession(context.Background()) })

	var calls int
	_ = mongo.WithSession(context.Background(), sess, func(ctx context.Context) error {
		_, err := run(ctx, c, ReadOp, "find", "test.kv", failing(&calls))
		return err
	})
	assert.Number(t, calls).Equal(3)
}

// TestRunRateLimitMatchesCommandName: a rate-limit rule keyed on the command
// name rejects the commands over the limit — the label is the instance's
// ("mongodb:<uri>" when the entry sets no service-name) and the action is the
// server command, which is what a rule author writes. This is the unit twin of
// the cloudnative example's burst.
func TestRunRateLimitMatchesCommandName(t *testing.T) {
	fact, err := ratelimit.NewFactory([]ratelimit.Provider{ratelimit.NewLocalProvider()})
	assert.Error(t, err).Nil()
	m, err := resilience.NewManager(fact)
	assert.Error(t, err).Nil()
	assert.Error(t, m.ApplyRateLimit(resilience.RateLimitSettings{Services: []resilience.RateLimitService{{
		Service: "mongodb:mongodb://127.0.0.1:27017",
		Rules: []resilience.RateLimitRule{{
			ActionMatch: matcher.ActionMatch{Exact: "insert"},
			Policy:      ratelimit.Policy{Limiter: "token-bucket", RateLimit: 5},
		}},
	}}})).Nil()
	c := &Client{chain: NewGuardCall(NewRawCall(),
		m.Wrap("mongodb:mongodb://127.0.0.1:27017", nil, resilience.TimeoutRetry{}),
		"mongodb:mongodb://127.0.0.1:27017", testProp, false)}

	var admitted, rejected int
	for range 40 {
		_, err := run(context.Background(), c, WriteOp, "insert", "test.kv", func(context.Context) (int, error) {
			return 0, nil
		})
		switch {
		case err == nil:
			admitted++
		case errors.Is(err, chain.ErrRateLimited):
			rejected++
		default:
			t.Fatalf("unexpected error: %v", err)
		}
	}
	assert.That(t, admitted > 0 && rejected > 0).True()
}
