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
	"strings"
	"testing"

	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	"go-spring.org/cloud/governance/dataplane/outbound/connpool"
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
	op := newTestClient().operation(context.Background(), "get", []any{"user:42"})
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
	op := newTestClient().operation(context.Background(), "get", []any{"user:42"})
	for _, a := range op.Observe.Metric.Attrs {
		assert.That(t, string(a.Key) == "db.statement").False()
	}
	assert.String(t, attrsLine(detailAttrs(op))).Equal("db.statement=get user:42")
}

// TestOperationWithoutArgCarriesNoDetail proves an argument-less command
// (PING) carries no detail, which is also what levelled its success log at
// Info rather than Debug.
func TestOperationWithoutArgCarriesNoDetail(t *testing.T) {
	assert.Number(t, len(detailAttrs(newTestClient().operation(context.Background(), "ping", nil)))).Equal(0)
}

// TestOperationTruncatesStatement proves a long key is bounded before it
// reaches the span or the log.
func TestOperationTruncatesStatement(t *testing.T) {
	op := newTestClient().operation(context.Background(), "get", []any{strings.Repeat("k", 512+50)})
	assert.Number(t, len(detailAttrs(op)[0].Value.AsString())).Equal(512)
}

// TestPipelineOperationDeclaresBatch proves a pipeline declares the batch
// identity ("pipeline") with no per-command detail.
func TestPipelineOperationDeclaresBatch(t *testing.T) {
	op := newTestClient().pipelineOperation(context.Background())
	assert.String(t, op.Request.Action).Equal("pipeline")
	assert.String(t, attrsLine(op.Observe.Metric.Attrs)).Equal("db.system=redis,db.operation=pipeline")
	assert.Number(t, len(detailAttrs(op))).Equal(0)
}

// TestPingIsQuiet proves the health-check PING still declares its identity
// but is levelled out of the everyday log: the skip rule sets QuietSuccess.
func TestPingIsQuiet(t *testing.T) {
	c := newTestClient()
	assert.That(t, c.operation(context.Background(), "PING", nil).Observe.Log.QuietSuccess).True()
	assert.That(t, c.operation(context.Background(), "get", nil).Observe.Log.QuietSuccess).False()
}
