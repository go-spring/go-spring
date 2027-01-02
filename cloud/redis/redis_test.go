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

package redis

import (
	"context"
	"errors"
	"strings"
	"testing"

	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	"go-spring.org/cloud/governance/dataplane/outbound/connpool"
	"go-spring.org/cloud/governance/dataplane/outbound/loadbalance"
	"go-spring.org/stdlib/testing/assert"
	"go.opentelemetry.io/otel/attribute"
)

// stubTerminal satisfies Terminal so the identity builders can be exercised
// without a driver.
type stubTerminal struct{}

func (stubTerminal) Do(_ context.Context, _ string, b *CmdBase) error {
	b.SetResult(nil, nil)
	return nil
}
func (stubTerminal) Batch(_ context.Context, _ string, cmds []*CmdBase) error {
	for _, b := range cmds {
		b.SetResult(nil, nil)
	}
	return nil
}
func (stubTerminal) Close() error              { return nil }
func (stubTerminal) Stats() connpool.PoolStats { return connpool.PoolStats{} }

func newTestClient() *Client {
	return NewClient(testRuntime(), ClientConfig{System: "redis", Service: "redis:test"}, stubTerminal{})
}

// attrsLine renders attributes as "k=v" pairs in slice order.
func attrsLine(attrs []attribute.KeyValue) string {
	parts := make([]string, 0, len(attrs))
	for _, a := range attrs {
		parts = append(parts, string(a.Key)+"="+a.Value.Emit())
	}
	return strings.Join(parts, ",")
}

// detailAttrs returns the operation's span attributes that are NOT metric
// labels — the per-call detail.
func detailAttrs(op chain.Operation) []attribute.KeyValue {
	labeled := make(map[attribute.Key]bool, len(op.Observe.Metric.Attrs))
	for _, a := range op.Observe.Metric.Attrs {
		labeled[a.Key] = true
	}
	var out []attribute.KeyValue
	for _, a := range op.Observe.Span.Attrs {
		if !labeled[a.Key] {
			out = append(out, a)
		}
	}
	return out
}

// TestOperationDeclaresFamilyVocabulary proves one command declares the
// identity the emitter needs: the command as the action, the family's metric
// prefix, the db.* labels and the family access-log tag.
func TestOperationDeclaresFamilyVocabulary(t *testing.T) {
	c := newTestClient()
	op := c.operation(context.Background(), c.NewCommand("get", "user:42"))
	assert.String(t, op.Request.Action).Equal("get")
	assert.String(t, op.Observe.Metric.Name).Equal("db.client")
	assert.String(t, attrsLine(op.Observe.Metric.Attrs)).Equal("db.system=redis,db.operation=get")
	assert.That(t, op.Observe.Log.Tag == accessTag).True()
	assert.String(t, op.Service).Equal("redis:test")
}

// TestOperationKeyStaysOutOfLabels is the cardinality guard: a key must reach
// the span and the log but never a metric label, or the series multiply
// without bound.
func TestOperationKeyStaysOutOfLabels(t *testing.T) {
	c := newTestClient()
	op := c.operation(context.Background(), c.NewCommand("get", "user:42"))
	for _, a := range op.Observe.Metric.Attrs {
		assert.That(t, string(a.Key) == "db.statement").False()
	}
	assert.String(t, attrsLine(detailAttrs(op))).Equal("db.statement=get user:42")
}

// TestOperationWithoutArgCarriesNoDetail proves an argument-less command
// (PING) carries no detail, which is also what levelled its success log at
// Info rather than Debug.
func TestOperationWithoutArgCarriesNoDetail(t *testing.T) {
	c := newTestClient()
	assert.Number(t, len(detailAttrs(c.operation(context.Background(), c.NewCommand("ping"))))).Equal(0)
}

// TestOperationTruncatesStatement proves a long key is bounded before it
// reaches the span or the log.
func TestOperationTruncatesStatement(t *testing.T) {
	c := newTestClient()
	op := c.operation(context.Background(), c.NewCommand("get", strings.Repeat("k", 512+50)))
	assert.Number(t, len(detailAttrs(op)[0].Value.AsString())).Equal(512)
}

// TestPipelineOperationDeclaresBatch proves a pipeline declares the batch
// identity ("pipeline") with no per-command detail.
func TestPipelineOperationDeclaresBatch(t *testing.T) {
	op := newTestClient().pipelineOperation(context.Background(), nil)
	assert.String(t, op.Request.Action).Equal("pipeline")
	assert.String(t, attrsLine(op.Observe.Metric.Attrs)).Equal("db.system=redis,db.operation=pipeline")
	assert.Number(t, len(detailAttrs(op))).Equal(0)
}

// TestOperationUsesConfiguredSystem pins the single system word: the
// configured System reaches the operation's db.system (metric, span, log and
// request) exactly as it labels the executor's access log and resilience
// metrics.
func TestOperationUsesConfiguredSystem(t *testing.T) {
	c := NewClient(testRuntime(), ClientConfig{System: "redigo", Service: "redis:test"}, stubTerminal{})
	op := c.operation(context.Background(), c.NewCommand("get", "user:42"))
	assert.String(t, op.Request.System).Equal("redigo")
	assert.String(t, attrsLine(op.Observe.Metric.Attrs)).Equal("db.system=redigo,db.operation=get")
	pop := c.pipelineOperation(context.Background(), nil)
	assert.String(t, pop.Request.System).Equal("redigo")
	assert.String(t, attrsLine(pop.Observe.Metric.Attrs)).Equal("db.system=redigo,db.operation=pipeline")
}

// TestPingIsQuiet proves the health-check PING still declares its identity
// but is levelled out of the everyday log: the skip rule sets QuietSuccess.
func TestPingIsQuiet(t *testing.T) {
	c := newTestClient()
	assert.That(t, c.operation(context.Background(), c.NewCommand("PING")).Observe.Log.QuietSuccess).True()
	assert.That(t, c.operation(context.Background(), c.NewCommand("get")).Observe.Log.QuietSuccess).False()
}

// TestProbeSettlesOnItsOwnRoad pins the probe's construction: it picks an
// endpoint, runs the terminal directly (no governed executor — no resilience,
// fault or observe in the stack), and settles the peer with the health-check
// provenance so the tracker's probe arm — not the request arm — carries the
// evidence. An application PING through the same client stays an ordinary
// governed call: the bypass is Probe's alone.
func TestProbeSettlesOnItsOwnRoad(t *testing.T) {
	var addrs []string
	term := &probeTerminal{do: func(addr string, b *CmdBase) error {
		addrs = append(addrs, addr)
		assert.String(t, b.cmd).Equal("PING")
		return nil
	}}
	pool, err := loadbalance.NewStaticPool("redis:test", "127.0.0.1:1")
	assert.That(t, err).Nil()
	c := NewClient(testRuntime(), ClientConfig{
		System: "redis", Service: "redis:test", Picker: pool,
	}, term)

	assert.That(t, c.Probe(context.Background())).Nil()
	assert.Slice(t, addrs).Equal([]string{"127.0.0.1:1"})

	// A failing terminal settles as probe evidence and surfaces the error.
	boom := errors.New("boom")
	term.do = func(addr string, b *CmdBase) error { return boom }
	assert.That(t, c.Probe(context.Background()) == boom).True()
}

// TestCloseReleasesTheAddressingRegistration pins the client's teardown debt:
// a picker that registered itself outside the client (a discovery-routed chain)
// is released on Close, so a rebuilt client can reuse the service label.
func TestCloseReleasesTheAddressingRegistration(t *testing.T) {
	p := &releasingPicker{}
	c := NewClient(testRuntime(), ClientConfig{
		System: "redis", Service: "redis:test", Picker: p,
	}, stubTerminal{})

	assert.That(t, c.Close()).Nil()
	assert.That(t, p.released).True()
}

// countingCloseTerminal counts its Close calls and returns a fixed error.
type countingCloseTerminal struct {
	stubTerminal
	closes int
	err    error
}

func (t *countingCloseTerminal) Close() error {
	t.closes++
	return t.err
}

// TestClientCloseIsIdempotent pins the mechanism guarantee: even a terminal
// whose Close is not idempotent is closed once, and repeated Client.Close calls
// return the same result.
func TestClientCloseIsIdempotent(t *testing.T) {
	boom := errors.New("close failed")
	term := &countingCloseTerminal{err: boom}
	c := NewClient(testRuntime(), ClientConfig{System: "redis", Service: "redis:test"}, term)

	assert.Error(t, c.Close()).Is(boom)
	assert.Error(t, c.Close()).Is(boom)
	assert.That(t, term.closes).Equal(1)
}

// releasingPicker records [Client.Close]'s release call; Pick is never reached
// in these tests.
type releasingPicker struct {
	loadbalance.Picker
	released bool
}

func (p *releasingPicker) Release() { p.released = true }

// probeTerminal is a [Terminal] whose Do delegates to a closure, so a test
// can drive both the success and failure halves of the probe road. Pointer
// receivers throughout: the client holds the terminal by interface, and a
// value copy would freeze the closure at construction.
type probeTerminal struct {
	do func(addr string, b *CmdBase) error
}

func (p *probeTerminal) Do(_ context.Context, addr string, b *CmdBase) error {
	return p.do(addr, b)
}
func (*probeTerminal) Batch(_ context.Context, _ string, cmds []*CmdBase) error {
	for _, b := range cmds {
		b.SetResult(nil, nil)
	}
	return nil
}
func (*probeTerminal) Close() error              { return nil }
func (*probeTerminal) Stats() connpool.PoolStats { return connpool.PoolStats{} }

// TestWriteCommandsNotRetriedByDefault pins the unified write-retry guard:
// reads follow the policy, writes and mixed pipelines never retry unless the
// instance opted in with RetryWrites.
func TestWriteCommandsNotRetriedByDefault(t *testing.T) {
	c := newTestClient()
	ctx := context.Background()
	assert.That(t, c.operation(ctx, c.NewCommand("get", "k")).NoRetry).False()
	assert.That(t, c.operation(ctx, c.NewCommand("mget", "k1", "k2")).NoRetry).False()
	assert.That(t, c.operation(ctx, c.NewCommand("set", "k", "v")).NoRetry).True()
	assert.That(t, c.operation(ctx, c.NewCommand("del", "k")).NoRetry).True()
	assert.That(t, c.operation(ctx, c.NewCommand("customcmd", "k")).NoRetry).True()
	assert.That(t, c.pipelineOperation(ctx, []*CmdBase{
		c.NewCommand("get", "k"), c.NewCommand("set", "k", "v"),
	}).NoRetry).True()
	assert.That(t, c.pipelineOperation(ctx, []*CmdBase{c.NewCommand("get", "k")}).NoRetry).False()

	opt := NewClient(testRuntime(), ClientConfig{System: "redis", Service: "redis:test", RetryWrites: true}, stubTerminal{})
	assert.That(t, opt.operation(ctx, opt.NewCommand("set", "k", "v")).NoRetry).False()
}
