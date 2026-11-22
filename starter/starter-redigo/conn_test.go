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

package StarterRedigo

import (
	"context"
	"errors"
	"net"
	"testing"

	"github.com/gomodule/redigo/redis"
	"go-spring.org/cloud/governance/capability/matcher"
	"go-spring.org/cloud/governance/capability/ratelimit"
	"go-spring.org/cloud/governance/dataplane/outbound/connpool"
	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
	gredis "go-spring.org/cloud/redis"
	"go-spring.org/stdlib/testing/assert"
)

// stubConn is a minimal redis.Conn recording the commands its Do receives.
type stubConn struct {
	redis.Conn
	calls []string // one entry per Do cmd
	reply any
	err   error
}

func (s *stubConn) Do(cmd string, args ...any) (any, error) {
	s.calls = append(s.calls, cmd)
	return s.reply, s.err
}
func (s *stubConn) Close() error              { return nil }
func (s *stubConn) Err() error                { return nil }
func (s *stubConn) Send(string, ...any) error { return nil }
func (s *stubConn) Flush() error              { return nil }
func (s *stubConn) Receive() (any, error)     { return nil, nil }

// newTestClient builds a Client whose pool dials inner and whose command chain
// carries the given interceptors — no resilience, no observe: the minimal
// harness for command-path tests, composed the way the real constructor does.
func newTestClient(t *testing.T, inner *stubConn, layers ...gredis.CommandInterceptor) *gredis.Client {
	cpool, err := connpool.NewPool(connpool.PoolConfig[redis.Conn]{
		Dial:      func(context.Context, string) (redis.Conn, error) { return inner, nil },
		CloseConn: func(rc redis.Conn) error { return rc.Close() },
	})
	if err != nil {
		panic(err)
	}
	p := gredis.NewClient(newGovernedRuntime(t, nil), gredis.ClientConfig{System: "redigo", Service: "svc"}, &terminal{cpool: cpool})
	p.Use(layers...) // same incremental wrap the constructor performs
	return p
}

// A short-circuiting interceptor must return its canned reply WITHOUT calling
// next, so the underlying conn is never reached.
func TestClient_InterceptorShortCircuitSkipsRedis(t *testing.T) {
	inner := &stubConn{reply: "from-redis"}
	calledNext := false
	p := newTestClient(t, inner, func(next gredis.CommandHandler) gredis.CommandHandler {
		return func(ctx context.Context, b *gredis.CmdBase) error {
			if b.Cmd() == "GET" {
				b.SetResult("cached", nil) // local hit — do not call next
				return nil
			}
			calledNext = true
			return next(ctx, b)
		}
	})

	reply, err := p.NewCommand("GET", "k").Result(context.Background())
	if err != nil {
		t.Fatalf("Do: %v", err)
	}
	if reply != "cached" {
		t.Fatalf("reply = %v, want cached short-circuit", reply)
	}
	if len(inner.calls) != 0 {
		t.Fatalf("inner conn reached (%v); short-circuit must skip Redis", inner.calls)
	}
	if calledNext {
		t.Fatal("interceptor called next for GET; short-circuit must not")
	}
}

// An observer-style interceptor calls next; the command reaches the inner conn
// and its result flows back. A non-short-circuited cmd also reaches the conn.
func TestClient_InterceptorCallingNextReachesRedis(t *testing.T) {
	inner := &stubConn{reply: "from-redis"}
	p := newTestClient(t, inner, func(next gredis.CommandHandler) gredis.CommandHandler {
		return func(ctx context.Context, b *gredis.CmdBase) error {
			if err := next(ctx, b); err != nil {
				return err
			}
			r, _ := b.Result(ctx)
			b.SetResult("wrapped:"+r.(string), nil)
			return nil
		}
	})

	reply, err := p.NewCommand("SET", "k", "v").Result(context.Background())
	if err != nil {
		t.Fatalf("Do: %v", err)
	}
	if reply != "wrapped:from-redis" {
		t.Fatalf("reply = %v, want wrapped:from-redis", reply)
	}
	if len(inner.calls) != 1 || inner.calls[0] != "SET" {
		t.Fatalf("inner calls = %v, want exactly [SET]", inner.calls)
	}
}

// The interceptor chain composes onion-style: the FIRST registered interceptor is
// the OUTERMOST layer — it runs before inner ones on the way in and after them
// on the way out.
func TestClient_InterceptorOnionOrder(t *testing.T) {
	inner := &stubConn{reply: "r"}
	var order []string
	outer := func(next gredis.CommandHandler) gredis.CommandHandler {
		return func(ctx context.Context, b *gredis.CmdBase) error {
			order = append(order, "outer-in")
			err := next(ctx, b)
			order = append(order, "outer-out")
			return err
		}
	}
	innerMw := func(next gredis.CommandHandler) gredis.CommandHandler {
		return func(ctx context.Context, b *gredis.CmdBase) error {
			order = append(order, "inner-in")
			return next(ctx, b)
		}
	}
	p := newTestClient(t, inner, innerMw, outer)

	reply, err := p.NewCommand("SET", "k", "v").Result(context.Background())
	if err != nil {
		t.Fatalf("Do: %v", err)
	}
	if reply != "r" {
		t.Fatalf("reply = %v, want r", reply)
	}
	want := []string{"outer-in", "inner-in", "outer-out"}
	if len(order) != len(want) {
		t.Fatalf("order = %v, want %v", order, want)
	}
	for i := range want {
		if order[i] != want[i] {
			t.Fatalf("order = %v, want %v", order, want)
		}
	}
	if len(inner.calls) != 1 || inner.calls[0] != "SET" {
		t.Fatalf("inner calls = %v, want exactly [SET]", inner.calls)
	}
}

// With no interceptors the chain is the governed core alone and the command
// reaches the conn.
func TestClient_NoInterceptorReachesRedis(t *testing.T) {
	inner := &stubConn{reply: 42}
	p := newTestClient(t, inner)

	reply, err := p.NewCommand("INCR", "counter").Result(context.Background())
	if err != nil {
		t.Fatalf("Do: %v", err)
	}
	if reply != 42 {
		t.Fatalf("reply = %v, want 42", reply)
	}
	if len(inner.calls) != 1 {
		t.Fatalf("inner calls = %v, want one", inner.calls)
	}
}

// Client.Use appends to the client's chain and recomposes; commands issued
// afterwards run the chain, outermost ahead of the built-in layers.
func TestClient_Use(t *testing.T) {
	inner := &stubConn{reply: "ok"}
	p := newTestClient(t, inner)
	p.Use(func(next gredis.CommandHandler) gredis.CommandHandler {
		return func(ctx context.Context, b *gredis.CmdBase) error {
			if b.Cmd() == "PING" {
				b.SetResult("intercepted", nil)
				return nil
			}
			return next(ctx, b)
		}
	})
	reply, err := p.NewCommand("PING").Result(context.Background())
	if err != nil {
		t.Fatalf("Do: %v", err)
	}
	if reply != "intercepted" {
		t.Fatalf("reply = %v, want intercepted", reply)
	}
	if len(inner.calls) != 0 {
		t.Fatalf("inner calls = %v, want none (short-circuit)", inner.calls)
	}
}

// TestUserInterceptorRunsOutsideTheRetryLoop pins the layer ORDER compose
// builds: the governed core is innermost (directly over the terminal), so a
// user layer sees ONE pass per command even while the executor runs two
// rounds. The order was once silently inverted by an "optimization"; this
// test keeps it a contract.
func TestUserInterceptorRunsOutsideTheRetryLoop(t *testing.T) {
	// The REAL retry loop, not a stand-in: a pushed schedule of one retry and
	// a connection whose first read is a transient reset — the contract under
	// test (the user layer sees ONE pass while the executor runs two rounds)
	// is asserted against the machinery production runs.
	fact, err := ratelimit.NewFactory([]ratelimit.Provider{ratelimit.NewLocalProvider()})
	if err != nil {
		t.Fatal(err)
	}
	m, err := resilience.NewManager(fact)
	if err != nil {
		t.Fatal(err)
	}
	assert.Error(t, m.ApplyTimeoutRetry(resilience.TimeoutRetrySettings{Services: []resilience.TimeoutRetryService{{
		Service: "svc",
		Rules: []resilience.TimeoutRetryRule{{
			ActionMatch:  matcher.ActionMatch{Exact: matcher.ServiceScopeAction},
			TimeoutRetry: resilience.TimeoutRetry{Retry: resilience.Retry{MaxRetries: 1}},
		}},
	}}})).Nil()
	inner := &flakyConn{stubConn: stubConn{reply: "ok"}}
	cpool, err := connpool.NewPool(connpool.PoolConfig[redis.Conn]{
		Dial:      func(context.Context, string) (redis.Conn, error) { return inner, nil },
		CloseConn: func(rc redis.Conn) error { return rc.Close() },
	})
	if err != nil {
		t.Fatal(err)
	}
	p := gredis.NewClient(newGovernedRuntime(t, m), gredis.ClientConfig{System: "redigo", Service: "svc"}, &terminal{cpool: cpool})

	var userPasses int
	p.Use(func(next gredis.CommandHandler) gredis.CommandHandler {
		return func(ctx context.Context, b *gredis.CmdBase) error {
			userPasses++
			return next(ctx, b)
		}
	})

	reply, err := p.NewCommand("GET", "k").Result(context.Background())
	if err != nil {
		t.Fatalf("Do: %v", err)
	}
	if reply != "ok" {
		t.Fatalf("reply = %v", reply)
	}
	if len(inner.calls) != 2 {
		t.Fatalf("terminal rounds = %d, want 2", len(inner.calls))
	}
	if userPasses != 1 {
		t.Fatalf("user layer passes = %d, want 1 (one pass per command, outside the retry loop)", userPasses)
	}
}

// flakyConn answers with a transient reset on the first round and the canned
// reply after — the "retry once" scenario.
type flakyConn struct {
	stubConn
	failed bool
}

func (f *flakyConn) Do(cmd string, args ...any) (any, error) {
	f.calls = append(f.calls, cmd)
	if !f.failed {
		f.failed = true
		return nil, &net.OpError{Op: "read", Net: "tcp", Err: errors.New("reset")}
	}
	return f.reply, nil
}

// pipelStubConn records the pipeline half: Send queues, Flush marks the
// boundary, Receive pops one queued reply per call.
type pipelStubConn struct {
	redis.Conn
	sent    []string
	flushes int
	out     []any
}

func (c *pipelStubConn) Send(cmd string, args ...any) error {
	c.sent = append(c.sent, cmd)
	return nil
}
func (c *pipelStubConn) Flush() error { c.flushes++; return nil }
func (c *pipelStubConn) Receive() (any, error) {
	if len(c.out) == 0 {
		return nil, errors.New("pipelStubConn: exhausted")
	}
	r := c.out[0]
	c.out = c.out[1:]
	if err, ok := r.(error); ok {
		return nil, err // a queued error models a reply-level error
	}
	return r, nil
}

// TestPipelineTypedFlush proves the batch path end to end: typed commands
// built on the Pipeline queue up, Flush executes the whole queue as ONE
// governed call on ONE pooled connection (one flush on the wire), and each
// command's Result reads its own answer in build order.
func TestPipelineTypedFlush(t *testing.T) {
	stub := &pipelStubConn{out: []any{"r1", "r2", "r3"}}
	cpool, err := connpool.NewPool(connpool.PoolConfig[redis.Conn]{
		Dial:      func(context.Context, string) (redis.Conn, error) { return stub, nil },
		CloseConn: func(rc redis.Conn) error { return rc.Close() },
	})
	if err != nil {
		t.Fatal(err)
	}
	p := gredis.NewClient(newGovernedRuntime(t, nil), gredis.ClientConfig{System: "redigo", Service: "svc"}, &terminal{cpool: cpool})

	pl := p.Pipeline()
	g1 := pl.Get(context.Background(), "k1")
	g2 := pl.Get(context.Background(), "k2")
	g3 := pl.Get(context.Background(), "k3")
	// Before Flush, a pipelined command holds no answer yet.
	if _, err := g1.Result(); !errors.Is(err, gredis.ErrPipelineNotFlushed) {
		t.Fatalf("pre-Flush Result err = %v, want ErrPipelineNotFlushed", err)
	}
	if err := pl.Flush(context.Background()); err != nil {
		t.Fatalf("Flush: %v", err)
	}

	assert.That(t, stub.flushes).Equal(1) // one batch, one wire flush
	assert.That(t, len(stub.sent)).Equal(3)
	for i, want := range []string{"r1", "r2", "r3"} {
		got, rerr := [3]*gredis.Cmd[string]{g1, g2, g3}[i].Result()
		if rerr != nil {
			t.Fatalf("Result %d: %v", i, rerr)
		}
		if got != want {
			t.Fatalf("Result %d = %q, want %q", i, got, want)
		}
	}
}

// TestPipelineCommandErrorKeepsSlots pins the batch path's error split: a
// server-side error on one command lands on that command's slot, the
// connection stays healthy, and the commands around it still get their own
// answers. The first real error is the batch outcome the executor classifies.
func TestPipelineCommandErrorKeepsSlots(t *testing.T) {
	stub := &pipelStubConn{out: []any{"ok", redis.Error("WRONGTYPE"), "later"}}
	cpool, err := connpool.NewPool(connpool.PoolConfig[redis.Conn]{
		Dial:      func(context.Context, string) (redis.Conn, error) { return stub, nil },
		CloseConn: func(rc redis.Conn) error { return rc.Close() },
	})
	if err != nil {
		t.Fatal(err)
	}
	p := gredis.NewClient(newGovernedRuntime(t, nil), gredis.ClientConfig{System: "redigo", Service: "svc"}, &terminal{cpool: cpool})

	pl := p.Pipeline()
	g1 := pl.Get(context.Background(), "k1")
	g2 := pl.Get(context.Background(), "k2")
	g3 := pl.Get(context.Background(), "k3")
	if err := pl.Flush(context.Background()); err == nil {
		t.Fatal("Flush: want the command error as the batch outcome")
	}
	if v, err := g1.Result(); err != nil || v != "ok" {
		t.Fatalf("g1 = %q, %v; want ok", v, err)
	}
	if _, err := g2.Result(); err == nil {
		t.Fatal("g2: want the server-side error")
	}
	if v, err := g3.Result(); err != nil || v != "later" {
		t.Fatalf("g3 = %q, %v; want later", v, err)
	}
}

// TestBatchInterceptorObserveShortCircuit proves two batch-layer postures over
// one Flush: observe the batch, and short-circuit a whole batch without
// reaching the pool.
func TestBatchInterceptorObserveShortCircuit(t *testing.T) {
	stub := &pipelStubConn{out: []any{"seen", "ok"}}
	cpool, err := connpool.NewPool(connpool.PoolConfig[redis.Conn]{
		Dial:      func(context.Context, string) (redis.Conn, error) { return stub, nil },
		CloseConn: func(rc redis.Conn) error { return rc.Close() },
	})
	if err != nil {
		t.Fatal(err)
	}
	p := gredis.NewClient(newGovernedRuntime(t, nil), gredis.ClientConfig{System: "redigo", Service: "svc"}, &terminal{cpool: cpool})

	var seenCmds []string
	p.UseBatch(func(next gredis.BatchHandler) gredis.BatchHandler {
		return func(ctx context.Context, cmds []*gredis.CmdBase) error {
			for _, c := range cmds {
				seenCmds = append(seenCmds, c.Cmd())
			}
			return next(ctx, cmds)
		}
	})

	pl := p.Pipeline()
	g := pl.Get(context.Background(), "k")
	_ = pl.Set(context.Background(), "k", "v")
	if err := pl.Flush(context.Background()); err != nil {
		t.Fatalf("Flush: %v", err)
	}
	assert.Slice(t, seenCmds).Equal([]string{"GET", "SET"})
	assert.Slice(t, stub.sent).Equal([]string{"GET", "SET"})
	r1, _ := g.Result()
	assert.That(t, r1).Equal("seen")

	// Short-circuit: a batch answered by the layer never reaches the pool.
	before := len(stub.sent)
	p.UseBatch(func(next gredis.BatchHandler) gredis.BatchHandler {
		return func(ctx context.Context, cmds []*gredis.CmdBase) error {
			for _, c := range cmds {
				c.SetResult("local", nil) // answered by the layer, in place
			}
			return nil
		}
	})
	pl2 := p.Pipeline()
	g2 := pl2.Get(context.Background(), "k")
	if err := pl2.Flush(context.Background()); err != nil {
		t.Fatalf("Flush 2: %v", err)
	}
	r, _ := g2.Result()
	assert.That(t, r).Equal("local")
	assert.That(t, len(stub.sent)).Equal(before) // nothing new on the wire
}
