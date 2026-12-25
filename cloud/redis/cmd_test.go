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
	"slices"
	"testing"

	"go-spring.org/cloud/governance/capability/ratelimit"
	"go-spring.org/cloud/governance/dataplane/outbound"
	"go-spring.org/cloud/governance/dataplane/outbound/connpool"
	clientfault "go-spring.org/cloud/governance/dataplane/outbound/fault"
	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
	"go-spring.org/cloud/traffic"
	"go-spring.org/stdlib/testing/assert"
)

// replyTerm answers every command with the canned reply, recording argv —
// the family client's memory of what the typed layer sent.
type replyTerm struct {
	argv    [][]any
	reply   any
	replies []any // consumed per call when set
	n       int
}

func (t *replyTerm) Do(_ context.Context, _ string, b *CmdBase) error {
	t.argv = append(t.argv, append([]any{b.Cmd()}, b.Args()...))
	if t.replies != nil {
		r := t.replies[min(t.n, len(t.replies)-1)]
		t.n++
		b.SetResult(r, nil)
		return nil
	}
	b.SetResult(t.reply, nil)
	return nil
}
func (t *replyTerm) Batch(_ context.Context, _ string, cmds []*CmdBase) error {
	t.argv = nil
	for i, c := range cmds {
		t.argv = append(t.argv, append([]any{c.Cmd()}, c.Args()...))
		if t.replies != nil {
			c.SetResult(t.replies[min(i, len(t.replies)-1)], nil)
		} else {
			c.SetResult(t.reply, nil)
		}
	}
	return nil
}
func (*replyTerm) Close() error              { return nil }
func (*replyTerm) Stats() connpool.PoolStats { return connpool.PoolStats{} }

// testRuntime builds the minimal governance runtime the family constructor
// derives its executor from: a resilience manager over the local limiter, an
// unarmed fault manager, the default traffic convention.
func testRuntime() *outbound.Runtime {
	fact, err := ratelimit.NewFactory([]ratelimit.Provider{ratelimit.NewLocalProvider()})
	if err != nil {
		panic(err)
	}
	res, err := resilience.NewManager(fact)
	if err != nil {
		panic(err)
	}
	return &outbound.Runtime{
		Resilience:  res,
		ClientFault: clientfault.NewManager(),
		Traffic:     traffic.NewDefaultPropagator(traffic.DefaultBinding()),
	}
}

func newTypedClient(t Terminal) *Client {
	return NewClient(testRuntime(), ClientConfig{System: "redis", Service: "redis:test"}, t)
}

// TestTypedCommandsRunThroughDo pins that the typed layer is sugar over Do:
// the argv the terminal sees is exactly the command the method names, with
// chained options appended in order.
func TestTypedCommandsRunThroughDo(t *testing.T) {
	term := &replyTerm{reply: "OK"}
	c := newTypedClient(term)
	ctx := context.Background()

	_, err := c.Set(ctx, "k", "v").Ex(10).Nx().Result()
	assert.Error(t, err).Nil()
	assert.Slice(t, term.argv[0]).Equal([]any{"SET", "k", "v", "EX", int64(10), "NX"})

	_, err = c.Get(ctx, "k").Result()
	assert.Error(t, err).Nil()
	assert.Slice(t, term.argv[1]).Equal([]any{"GET", "k"})
}

// TestScanCoversReplyShapes exercises the generic converter across the
// drivers' spellings: both bulk forms, integers, flat maps, zset pairs, and
// the miss sentinel.
func TestScanCoversReplyShapes(t *testing.T) {
	ctx := context.Background()

	c := newTypedClient(&replyTerm{reply: []byte("hello")})
	v, err := c.Get(ctx, "k").Result() // redigo spelling
	assert.Error(t, err).Nil()
	assert.String(t, v).Equal("hello")

	c = newTypedClient(&replyTerm{reply: "hello"})
	v, err = c.Get(ctx, "k").Result() // string spelling
	assert.Error(t, err).Nil()
	assert.String(t, v).Equal("hello")

	c = newTypedClient(&replyTerm{reply: int64(42)})
	n, err := c.Incr(ctx, "k").Result()
	assert.Error(t, err).Nil()
	assert.That(t, n).Equal(int64(42))

	c = newTypedClient(&replyTerm{reply: []any{"a", "1", "b", "2"}})
	m, err := c.HGetAll(ctx, "k").Result()
	assert.Error(t, err).Nil()
	assert.That(t, m["a"]).Equal("1")

	c = newTypedClient(&replyTerm{reply: []any{"m1", "1.5", "m2", "2.5"}})
	zs, err := c.ZRangeWithScores(ctx, "k", 0, -1).Result()
	assert.Error(t, err).Nil()
	assert.That(t, len(zs)).Equal(2)
	assert.That(t, zs[0].Score).Equal(1.5)

	c = newTypedClient(&replyTerm{reply: int64(1)})
	ok, err := c.SetNX(ctx, "k", "v").Result()
	assert.Error(t, err).Nil()
	assert.That(t, ok).Equal(int64(1))

	// The bool scan reads the SETNX-style 1/0 reply (reached by a T=bool caller).
	b, berr := Scan[bool](int64(1), nil)
	assert.Error(t, berr).Nil()
	assert.That(t, b).True()

	// A miss surfaces as the family sentinel.
	c = newTypedClient(&missTerm{})
	_, err = c.Get(ctx, "k").Result()
	assert.That(t, errors.Is(err, ErrNil)).True()
}

// TestResultUsesCommandCtx pins the binding: the ctx the command was built
// with is the one the terminal executes on, passed through the resolver
// explicitly rather than captured by a closure.
func TestResultUsesCommandCtx(t *testing.T) {
	type ctxKey struct{}
	ctx := context.WithValue(context.Background(), ctxKey{}, "tenant")

	term := &ctxTerm{replyTerm: replyTerm{reply: "v"}}
	c := newTypedClient(term)
	_, err := c.Get(ctx, "k").Result()
	assert.Error(t, err).Nil()
	assert.That(t, term.ctx.Value(ctxKey{})).Equal("tenant")
}

// ctxTerm records the execution ctx the terminal was handed.
type ctxTerm struct {
	replyTerm
	ctx context.Context
}

func (t *ctxTerm) Do(ctx context.Context, addr string, b *CmdBase) error {
	t.ctx = ctx
	return t.replyTerm.Do(ctx, addr, b)
}

// missTerm answers every Do with the family miss sentinel.
type missTerm struct{ replyTerm }

func (*missTerm) Do(_ context.Context, _ string, b *CmdBase) error {
	b.SetResult(nil, ErrNil)
	return ErrNil
}

// TestInterceptorRewritesArgs pins the rewrite contract: a layer may prefix a
// key in place (SetArg), and the terminal receives the rewritten words. The
// command word itself is not writable, so it stays what the caller built.
func TestInterceptorRewritesArgs(t *testing.T) {
	term := &replyTerm{reply: "OK"}
	c := newTypedClient(term)
	c.Use(func(next CommandHandler) CommandHandler {
		return func(ctx context.Context, b *CmdBase) error {
			b.SetArg(0, "pfx:"+b.Args()[0].(string))
			return next(ctx, b)
		}
	})

	if _, err := c.NewCommand("SET", "k", "v").Result(context.Background()); err != nil {
		t.Fatalf("Do: %v", err)
	}
	want := []any{"SET", "pfx:k", "v"}
	if len(term.argv) != 1 || !slices.Equal(term.argv[0], want) {
		t.Fatalf("terminal argv = %v, want %v", term.argv, want)
	}
}

// TestIsolationInterceptorExample shows the application-side recipe for the
// load-test isolation requirement: a command interceptor prefixes every key,
// and after a WRITE caps the key's TTL at four hours. The cap is one
// "EXPIRE key 14400 LT": LT means min(existing, 14400), so a persistent key is
// capped, a longer TTL is shortened, and a shorter one is left untouched. This
// is user policy built on the family's primitives (KeyPos, SetArg,
// Writes), not framework behavior.
func TestIsolationInterceptorExample(t *testing.T) {
	term := &replyTerm{reply: "OK"}
	c := newTypedClient(term)
	ctx := context.Background()

	const capSeconds = int64(4 * 3600)
	c.Use(func(next CommandHandler) CommandHandler {
		return func(ctx context.Context, b *CmdBase) error {
			for _, i := range b.KeyPos() {
				b.SetArg(i, "pts:"+b.Args()[i].(string))
			}
			if err := next(ctx, b); err != nil {
				return err
			}
			for _, i := range b.WriteKeyPos() {
				// The side command rides the GOVERNED path and declares no
				// key positions: key-acting layers (the prefix above) act on
				// declared positions only, so an already-prefixed key is not
				// rewritten twice — each layer's judgment, no forced bypass.
				if _, err := c.NewCommand("EXPIRE", b.Args()[i], capSeconds, "LT").Result(ctx); err != nil {
					return err
				}
			}
			return nil
		}
	})

	if _, err := c.Set(ctx, "k", "v").Result(); err != nil {
		t.Fatalf("Set: %v", err)
	}
	if _, err := c.Get(ctx, "k").Result(); err != nil {
		t.Fatalf("Get: %v", err)
	}
	// A dest+source command caps only the destination, never the sources.
	if _, err := c.PFMerge(ctx, "dest", "a", "b").Result(); err != nil {
		t.Fatalf("PFMerge: %v", err)
	}

	want := [][]any{
		{"SET", "pts:k", "v"},
		{"EXPIRE", "pts:k", capSeconds, "LT"},
		{"GET", "pts:k"}, // a read is prefixed but never capped
		{"PFMERGE", "pts:dest", "pts:a", "pts:b"},
		{"EXPIRE", "pts:dest", capSeconds, "LT"}, // only the destination
	}
	if len(term.argv) != len(want) {
		t.Fatalf("terminal argv = %v, want %v", term.argv, want)
	}
	for i := range want {
		if !slices.Equal(term.argv[i], want[i]) {
			t.Fatalf("argv[%d] = %v, want %v", i, term.argv[i], want[i])
		}
	}
}

// batchIsolation is the pipeline counterpart of the single-command recipe: a
// batch runs as ONE round trip, so it prefixes every queued command's keys
// before the batch runs, then caps each write's TTL once the batch succeeded.
// A pipeline command never passes through a per-command interceptor, which is
// why this shape is a batch interceptor rather than a CommandInterceptor.
func batchIsolation(c *Client, prefix string, capSeconds int64) BatchInterceptor {
	return func(next BatchHandler) BatchHandler {
		return func(ctx context.Context, cmds []*CmdBase) error {
			for _, b := range cmds {
				for _, i := range b.KeyPos() {
					b.SetArg(i, prefix+b.Args()[i].(string))
				}
			}
			if err := next(ctx, cmds); err != nil {
				return err
			}
			for _, b := range cmds {
				for _, i := range b.WriteKeyPos() {
					// Same recipe as the single-command path: the side
					// command rides the governed path with no declared key
					// positions, so key-acting layers skip it.
					if _, err := c.NewCommand("EXPIRE", b.Args()[i], capSeconds, "LT").Result(ctx); err != nil {
						return err
					}
				}
			}
			return nil
		}
	}
}

// TestCmdBaseResultExecutesCarrier pins the public carrier execution: a
// client-built carrier runs through the chain on its own Result, and a
// pipeline-built one reports pending until Flush, then answers.
func TestCmdBaseResultExecutesCarrier(t *testing.T) {
	term := &replyTerm{reply: "OK"}
	c := newTypedClient(term)
	ctx := context.Background()

	b := c.NewCommand("GET", "k").WithKeyPos(0)
	v, err := b.Result(ctx)
	if err != nil || v != "OK" {
		t.Fatalf("client carrier Result = %v, %v; want OK", v, err)
	}

	pl := c.Pipeline()
	pb := pl.NewCommand("GET", "k").WithKeyPos(0)
	if _, err := pb.Result(ctx); !errors.Is(err, ErrPipelineNotFlushed) {
		t.Fatalf("pipeline carrier Result = %v, want ErrPipelineNotFlushed", err)
	}
	if err := pl.Flush(ctx); err != nil {
		t.Fatalf("Flush: %v", err)
	}
	if v, err := pb.Result(ctx); err != nil || v != "OK" {
		t.Fatalf("pipeline carrier Result after Flush = %v, %v; want OK", v, err)
	}
}

// TestDoCarriesDeclaredKeyPos shows the escape hatch for a command the typed
// surface does not cover (BFRESERVE): the caller builds the carrier, declares
// its key positions, and Do runs it through the same chain — so a key-acting
// interceptor sees the keys exactly as it would on a typed command. The two
// policies the declarations feed: every KeyPos is prefix-rewritten before the
// round, every WriteKeyPos is TTL-capped after it (the EXPIRE side command
// rides the governed path, declaring no key positions so key-acting layers
// skip it — each layer's own judgment). WithWriteKeyPos alone declares the
// key — a write key joins KeyPos too. What no static declaration can express
// is a CONDITIONAL write (MIGRATE's key stays only when COPY is chained):
// such a command's caller declares what its worst case leaves behind.
func TestDoCarriesDeclaredKeyPos(t *testing.T) {
	term := &replyTerm{reply: "OK"}
	c := newTypedClient(term)
	ctx := context.Background()

	const capSeconds = int64(4 * 3600)
	c.Use(func(next CommandHandler) CommandHandler {
		return func(ctx context.Context, b *CmdBase) error {
			for _, i := range b.KeyPos() {
				b.SetArg(i, "pts:"+b.Args()[i].(string))
			}
			if err := next(ctx, b); err != nil {
				return err
			}
			for _, i := range b.WriteKeyPos() {
				// The side command rides the GOVERNED path and declares no
				// key positions: key-acting layers (the prefix above) act on
				// declared positions only, so an already-prefixed key is not
				// rewritten twice — each layer's judgment, no forced bypass.
				if _, err := c.NewCommand("EXPIRE", b.Args()[i], capSeconds, "LT").Result(ctx); err != nil {
					return err
				}
			}
			return nil
		}
	})

	if _, err := c.NewCommand("BFRESERVE", "filter", "item").
		WithWriteKeyPos(0).Result(ctx); err != nil {
		t.Fatalf("Result: %v", err)
	}

	want := [][]any{
		{"BFRESERVE", "pts:filter", "item"},
		{"EXPIRE", "pts:filter", capSeconds, "LT"},
	}
	if len(term.argv) != len(want) {
		t.Fatalf("terminal argv = %v, want %v", term.argv, want)
	}
	for i := range want {
		if !slices.Equal(term.argv[i], want[i]) {
			t.Fatalf("argv[%d] = %v, want %v", i, term.argv[i], want[i])
		}
	}
}

// TestPipelineNewCommandQueuesCarrier covers the batch escape hatch: a carrier
// built outside the typed surface is queued on the pipeline and answered by
// Flush, like any typed command.
func TestPipelineNewCommandQueuesCarrier(t *testing.T) {
	term := &replyTerm{reply: "OK"}
	c := newTypedClient(term)
	ctx := context.Background()

	pl := c.Pipeline()
	b := pl.NewCommand("GET", "k").WithKeyPos(0)
	if err := pl.Flush(ctx); err != nil {
		t.Fatalf("Flush: %v", err)
	}
	if v, err := b.Result(ctx); err != nil || v != "OK" {
		t.Fatalf("Result = %v, %v; want OK", v, err)
	}

	want := []any{"GET", "k"}
	if len(term.argv) != 1 || !slices.Equal(term.argv[0], want) {
		t.Fatalf("terminal argv = %v, want %v", term.argv, want)
	}
}

// TestIsolationInterceptorPipelineExample covers the same isolation requirement
// on the batch path: the whole pipeline is one governed round trip, keys are
// prefixed before it runs, and only successful writes get their TTL capped.
func TestIsolationInterceptorPipelineExample(t *testing.T) {
	term := &replyTerm{reply: "OK"}
	c := newTypedClient(term)
	ctx := context.Background()

	const capSeconds = int64(4 * 3600)
	c.UseBatch(batchIsolation(c, "pts:", capSeconds))

	pl := c.Pipeline()
	set := pl.Set(ctx, "k", "v")
	get := pl.Get(ctx, "k")
	if err := pl.Flush(ctx); err != nil {
		t.Fatalf("Flush: %v", err)
	}
	if _, err := set.Result(); err != nil {
		t.Fatalf("Set: %v", err)
	}
	if _, err := get.Result(); err != nil {
		t.Fatalf("Get: %v", err)
	}

	want := [][]any{
		{"SET", "pts:k", "v"},
		{"GET", "pts:k"}, // a read is prefixed but never capped
		{"EXPIRE", "pts:k", capSeconds, "LT"},
	}
	if len(term.argv) != len(want) {
		t.Fatalf("terminal argv = %v, want %v", term.argv, want)
	}
	for i := range want {
		if !slices.Equal(term.argv[i], want[i]) {
			t.Fatalf("argv[%d] = %v, want %v", i, term.argv[i], want[i])
		}
	}
}
