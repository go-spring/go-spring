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
	"go-spring.org/cloud/governance/dataplane/outbound"
	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	"go-spring.org/cloud/governance/dataplane/outbound/connpool"
	clientfault "go-spring.org/cloud/governance/dataplane/outbound/fault"
	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
	"go-spring.org/cloud/observability/attrs"
	gredis "go-spring.org/cloud/redis"
	"go-spring.org/cloud/traffic"
	"go-spring.org/stdlib/testing/assert"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

// testProp is the process traffic convention the tests build operations with.
var testProp = traffic.NewDefaultPropagator(traffic.DefaultBinding())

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

// DoContext is the ONLY path the terminal runs: the round's deadline must reach
// the wire, so the stub implements the ctx-aware interface (which also requires
// ReceiveContext).
func (s *stubConn) DoContext(_ context.Context, cmd string, args ...any) (any, error) {
	return s.Do(cmd, args...)
}

func (s *stubConn) ReceiveContext(context.Context) (any, error) { return s.Receive() }
func (s *stubConn) Close() error                                { return nil }
func (s *stubConn) Err() error                                  { return nil }
func (s *stubConn) Send(string, ...any) error                   { return nil }
func (s *stubConn) Flush() error                                { return nil }
func (s *stubConn) Receive() (any, error)                       { return nil, nil }

// newTestClient builds a Client whose pool dials inner and whose command chain
// carries the given interceptors — no resilience, no observe: the minimal
// harness for command-path tests, composed the way the real constructor does.
func newTestClient(t *testing.T, inner *stubConn, layers ...gredis.CommandInterceptor) *gredis.Client {
	cpool, err := connpool.NewPool(connpool.PoolConfig[redisConn]{
		Dial: func(context.Context, string) (redisConn, error) {
			return redisConn{conn: inner, raw: &netConn{}}, nil
		},
		CloseConn: func(d redisConn) error { return d.conn.Close() },
	})
	if err != nil {
		panic(err)
	}
	p := gredis.NewClient(newGovernedRuntime(t, nil), gredis.ClientConfig{System: "redigo", Service: "svc"}, &terminal{cpool: cpool})
	p.Use(layers...) // same incremental wrap the constructor performs
	return p
}

// newGovernedRuntime builds the minimal governance runtime the family
// constructor derives its executor from: a resilience manager (optionally the
// caller's, pre-loaded with documents), an unarmed fault manager, the test
// traffic convention. The pool observer stays nil — no metrics to report.
func newGovernedRuntime(t *testing.T, m *resilience.Manager) *outbound.Runtime {
	t.Helper()
	if m == nil {
		fact, err := ratelimit.NewFactory([]ratelimit.Provider{ratelimit.NewLocalProvider()})
		if err != nil {
			t.Fatal(err)
		}
		m, err = resilience.NewManager(fact)
		if err != nil {
			t.Fatal(err)
		}
	}
	return &outbound.Runtime{
		Resilience:  m,
		ClientFault: clientfault.NewManager(),
		Traffic:     testProp,
	}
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
	cpool, err := connpool.NewPool(connpool.PoolConfig[redisConn]{
		Dial: func(context.Context, string) (redisConn, error) {
			return redisConn{conn: inner, raw: &netConn{}}, nil
		},
		CloseConn: func(d redisConn) error { return d.conn.Close() },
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

func (f *flakyConn) DoContext(_ context.Context, cmd string, args ...any) (any, error) {
	return f.Do(cmd, args...)
}

// ctxStubConn implements the ctx-aware path, which is the one under test: the
// wrapper falls back to the context-less Do when the inner conn lacks
// DoContext, and that fallback roots the span in context.Background().
type ctxStubConn struct {
	redis.Conn
	reply           any
	doContexts      int
	receiveContexts int
}

func (s *ctxStubConn) Do(string, ...any) (any, error) { return s.reply, nil }
func (s *ctxStubConn) DoContext(context.Context, string, ...any) (any, error) {
	s.doContexts++
	return s.reply, nil
}

func (s *ctxStubConn) ReceiveContext(context.Context) (any, error) {
	s.receiveContexts++
	return s.reply, nil
}
func (s *ctxStubConn) Close() error              { return nil }
func (s *ctxStubConn) Err() error                { return nil }
func (s *ctxStubConn) Send(string, ...any) error { return nil }
func (s *ctxStubConn) Flush() error              { return nil }
func (s *ctxStubConn) Receive() (any, error)     { return nil, nil }

// attrsOf flattens a span's attributes. Value.Emit, not AsString: AsString
// renders any non-STRING value as the empty string, which would make an
// assertion on a bool attribute pass vacuously.
func attrsOf(s sdktrace.ReadOnlySpan) map[string]string {
	m := make(map[string]string, len(s.Attributes()))
	for _, a := range s.Attributes() {
		m[string(a.Key)] = a.Value.Emit()
	}
	return m
}

// TestDoContextSpanCarriesSpanAttributes locks the "reachable without
// holding the span" shape documented in cloud/observability/attrs/README.md: the
// command's span is created inside the interceptor chain, so a user layer -
// which is outermost - can only annotate the ctx it forwards. Both the
// caller's annotation and the layer's must end up on that span.
func TestDoContextSpanCarriesSpanAttributes(t *testing.T) {
	sr := tracetest.NewSpanRecorder()
	tp := sdktrace.NewTracerProvider(
		sdktrace.WithSpanProcessor(attrs.SpanAttributesProcessor()),
		sdktrace.WithSpanProcessor(sr),
	)
	prev := otel.GetTracerProvider()
	otel.SetTracerProvider(tp)
	defer func() {
		otel.SetTracerProvider(prev)
		_ = tp.Shutdown(context.Background())
	}()

	inner := &ctxStubConn{reply: "v"}

	// The user's interceptor never sees a span: it annotates the ctx and
	// forwards, exactly as the README's recipe says.
	user := gredis.CommandInterceptor(func(next gredis.CommandHandler) gredis.CommandHandler {
		return func(ctx context.Context, b *gredis.CmdBase) error {
			ctx = attrs.WithSpanAttributes(ctx, attribute.String("tenant", "acme"))
			return next(ctx, b)
		}
	})
	// The resilience layer declares the command's identity and the executor
	// emits from it — one merged layer.
	cpool, err := connpool.NewPool(connpool.PoolConfig[redisConn]{
		Dial: func(context.Context, string) (redisConn, error) {
			return redisConn{conn: inner, raw: &netConn{}}, nil
		},
		CloseConn: func(d redisConn) error { return d.conn.Close() },
	})
	if err != nil {
		t.Fatal(err)
	}
	p := gredis.NewClient(newGovernedRuntime(t, nil), gredis.ClientConfig{System: "redigo", Service: "svc"}, &terminal{cpool: cpool})
	p.Use(user)

	ctx := attrs.WithSpanAttributes(context.Background(),
		attribute.String("deployment", "canary"))
	if _, err := p.NewCommand("GET", "k").Result(ctx); err != nil {
		t.Fatalf("DoContext: %v", err)
	}

	assert.That(t, inner.doContexts).Equal(1)
	spans := sr.Ended()
	assert.That(t, len(spans)).Equal(1)
	assert.That(t, spans[0].Name()).Equal("GET")
	got := attrsOf(spans[0])
	assert.That(t, got["tenant"]).Equal("acme")
	assert.That(t, got["deployment"]).Equal("canary")
	// The family's own attributes are still set on the same span.
	assert.That(t, got["db.system"]).Equal("redigo")
}

// TestInterceptorRetriesTransient proves the transport class reaches the retry
// loop while the caller still receives the original error.
func TestInterceptorRetriesTransient(t *testing.T) {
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
			TimeoutRetry: resilience.TimeoutRetry{Retry: resilience.Retry{MaxRetries: 2}},
		}},
	}}})).Nil()

	boom := &net.OpError{Op: "read", Net: "tcp", Err: errors.New("reset")}
	inner := &stubConn{err: boom}
	cpool, err := connpool.NewPool(connpool.PoolConfig[redisConn]{
		Dial: func(context.Context, string) (redisConn, error) {
			return redisConn{conn: inner, raw: &netConn{}}, nil
		},
		CloseConn: func(d redisConn) error { return d.conn.Close() },
	})
	if err != nil {
		t.Fatal(err)
	}
	p := gredis.NewClient(newGovernedRuntime(t, m), gredis.ClientConfig{System: "redigo", Service: "svc"}, &terminal{cpool: cpool})

	_, seen := p.NewCommand("GET", []any{"k"}).Result(context.Background())
	assert.Error(t, seen).Is(boom)
	assert.Number(t, len(inner.calls)).Equal(3)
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

// The batch path asserts ConnWithContext; only ReceiveContext is exercised.
func (*pipelStubConn) DoContext(context.Context, string, ...any) (any, error) {
	panic("unused")
}
func (c *pipelStubConn) ReceiveContext(context.Context) (any, error) { return c.Receive() }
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
	cpool, err := connpool.NewPool(connpool.PoolConfig[redisConn]{
		Dial: func(context.Context, string) (redisConn, error) {
			return redisConn{conn: stub, raw: &netConn{}}, nil
		},
		CloseConn: func(d redisConn) error { return d.conn.Close() },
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
	cpool, err := connpool.NewPool(connpool.PoolConfig[redisConn]{
		Dial: func(context.Context, string) (redisConn, error) {
			return redisConn{conn: stub, raw: &netConn{}}, nil
		},
		CloseConn: func(d redisConn) error { return d.conn.Close() },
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
	cpool, err := connpool.NewPool(connpool.PoolConfig[redisConn]{
		Dial: func(context.Context, string) (redisConn, error) {
			return redisConn{conn: stub, raw: &netConn{}}, nil
		},
		CloseConn: func(d redisConn) error { return d.conn.Close() },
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

// TestConnectionFate pins the rule useConn encodes: a miss and a server-side
// reply error are ANSWERS — the connection goes back to the pool and the next
// command reuses it (one dial for both). Only a transport failure, where the
// stream position is unknown, discards the connection (a second dial).
func TestConnectionFate(t *testing.T) {
	tests := []struct {
		name      string
		err       error
		wantDials int
	}{
		{"miss (nil reply)", nil, 1},
		{"miss (ErrNil sentinel)", redis.ErrNil, 1},
		{"server-side error", redis.Error("WRONGTYPE"), 1},
		{"transport error", &net.OpError{Op: "read", Net: "tcp", Err: errors.New("reset")}, 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dials := 0
			inner := &stubConn{err: tt.err}
			cpool, err := connpool.NewPool(connpool.PoolConfig[redisConn]{
				Dial: func(context.Context, string) (redisConn, error) {
					dials++
					return redisConn{conn: inner, raw: &netConn{}}, nil
				},
				CloseConn: func(redisConn) error { return nil },
			})
			if err != nil {
				t.Fatal(err)
			}
			c := gredis.NewClient(newGovernedRuntime(t, nil),
				gredis.ClientConfig{System: "redigo", Service: "svc"}, &terminal{cpool: cpool})

			for range 2 {
				_, _ = c.NewCommand("GET", "k").Result(context.Background())
			}
			assert.Number(t, dials).Equal(tt.wantDials)
		})
	}
}

// TestNilReplyIsAMiss pins the translation redigo needs: its DoContext reports
// a nil reply as (nil, nil), while the family contract treats a nil reply as
// [gredis.ErrNil] — the word cache misses and callers classify on.
func TestNilReplyIsAMiss(t *testing.T) {
	p := newTestClient(t, &stubConn{}) // (nil, nil) on every command

	_, err := p.NewCommand("GET", "absent").Result(context.Background())
	assert.Error(t, err).Is(gredis.ErrNil)
}

// cancelOnSendConn cancels the batch's context from inside the first Send, so
// the budget check — not a blocking write — is what stops the rest.
type cancelOnSendConn struct {
	*pipelStubConn
	cancel context.CancelFunc
}

func (c *cancelOnSendConn) Send(cmd string, args ...any) error {
	err := c.pipelStubConn.Send(cmd, args...)
	c.cancel()
	return err
}

// newBatchClient builds a family client over a canned pipeline connection.
// maxBatch is the terminal's chunk ceiling: 0 sends every batch in one write.
func newBatchClient(t *testing.T, conn redis.Conn, maxBatch int) *gredis.Client {
	t.Helper()
	cpool, err := connpool.NewPool(connpool.PoolConfig[redisConn]{
		Dial: func(context.Context, string) (redisConn, error) {
			return redisConn{conn: conn, raw: &netConn{}}, nil
		},
		CloseConn: func(redisConn) error { return nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	return gredis.NewClient(newGovernedRuntime(t, nil),
		gredis.ClientConfig{System: "redigo", Service: "svc"}, &terminal{cpool: cpool, maxBatch: maxBatch})
}

// TestBatchSplitsAtMaxBatchSize pins the chunked batch: a batch wider than
// maxBatch is written and read in consecutive chunks on ONE connection, while
// the caller still sees one Flush and each command reads its own answer in
// build order.
func TestBatchSplitsAtMaxBatchSize(t *testing.T) {
	stub := &pipelStubConn{out: []any{"r1", "r2", "r3", "r4", "r5"}}
	c := newBatchClient(t, stub, 2)

	pl := c.Pipeline()
	gs := []*gredis.Cmd[string]{
		pl.Get(context.Background(), "k1"),
		pl.Get(context.Background(), "k2"),
		pl.Get(context.Background(), "k3"),
		pl.Get(context.Background(), "k4"),
		pl.Get(context.Background(), "k5"),
	}
	if err := pl.Flush(context.Background()); err != nil {
		t.Fatalf("Flush: %v", err)
	}
	assert.Number(t, stub.flushes).Equal(3) // 2 + 2 + 1
	assert.Number(t, len(stub.sent)).Equal(5)
	for i, want := range []string{"r1", "r2", "r3", "r4", "r5"} {
		got, err := gs[i].Result()
		if err != nil || got != want {
			t.Fatalf("Result %d = %q, %v; want %q", i, got, err, want)
		}
	}
}

// TestBatchTransportFailureMidWay pins the partial-execution contract of a
// chunked batch. A transport failure while reading the second chunk leaves
// three kinds of slot: the first chunk keeps the answers it already got, the
// failing chunk's unanswered commands carry the failure itself (they may have
// executed), and every later chunk is [gredis.ErrNotSent] — never sent, so
// certainly not executed. The Flush returns the transport failure.
func TestBatchTransportFailureMidWay(t *testing.T) {
	// Two replies only: the first chunk is answered, the second finds the
	// stream dead.
	stub := &pipelStubConn{out: []any{"r1", "r2"}}
	c := newBatchClient(t, stub, 2)

	pl := c.Pipeline()
	gs := []*gredis.Cmd[string]{
		pl.Get(context.Background(), "k1"),
		pl.Get(context.Background(), "k2"),
		pl.Get(context.Background(), "k3"),
		pl.Get(context.Background(), "k4"),
		pl.Get(context.Background(), "k5"),
	}
	assert.Error(t, pl.Flush(context.Background())).Matches("exhausted")
	assert.Number(t, stub.flushes).Equal(2) // the third chunk never went out

	for i, want := range []string{"r1", "r2"} {
		got, err := gs[i].Result()
		if err != nil || got != want {
			t.Fatalf("Result %d = %q, %v; want %q", i, got, err, want)
		}
	}
	for i := 2; i < 5; i++ {
		_, err := gs[i].Result()
		if i < 4 {
			assert.Error(t, err).Matches("exhausted") // sent, reply unknown
		} else {
			assert.Error(t, err).Is(gredis.ErrNotSent) // never written
		}
	}
}

// TestBatchBudgetEndsBetweenChunks pins the barrier between chunks: when the
// round's budget ends after a chunk completed, the next chunk is not flushed
// and every command from it on is [gredis.ErrNotSent].
func TestBatchBudgetEndsBetweenChunks(t *testing.T) {
	stub := &pipelStubConn{out: []any{"r1", "r2"}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c := newBatchClient(t, &cancelOnReplyConn{pipelStubConn: stub, cancel: cancel, after: 2}, 2)

	pl := c.Pipeline()
	gs := []*gredis.Cmd[string]{
		pl.Get(ctx, "k1"),
		pl.Get(ctx, "k2"),
		pl.Get(ctx, "k3"),
		pl.Get(ctx, "k4"),
	}
	assert.Error(t, pl.Flush(ctx)).Is(context.Canceled)
	assert.Number(t, stub.flushes).Equal(1) // the second chunk stopped at the barrier
	assert.Number(t, len(stub.sent)).Equal(4)
	for i := 2; i < 4; i++ {
		_, err := gs[i].Result()
		assert.Error(t, err).Is(gredis.ErrNotSent)
	}
}

// cancelOnReplyConn cancels the batch's context once it has handed out its
// `after`-th reply, so the budget ends between chunks rather than inside one.
type cancelOnReplyConn struct {
	*pipelStubConn
	cancel context.CancelFunc
	after  int
}

func (c *cancelOnReplyConn) ReceiveContext(ctx context.Context) (any, error) {
	r, err := c.Receive()
	if c.after--; c.after == 0 {
		c.cancel()
	}
	return r, err
}

// TestBatchBudgetGuard pins the Flush barrier: writes are bounded at the
// transport level (netConn caps the socket write deadline), so no per-command
// polling is needed — but a batch whose budget ended must not flush its queue.
// A partial pipeline is discarded, never reused (stream position unknown).
func TestBatchBudgetGuard(t *testing.T) {
	stub := &pipelStubConn{out: []any{"r1", "r2"}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c := newBatchClient(t, &cancelOnSendConn{pipelStubConn: stub, cancel: cancel}, 0)

	pl := c.Pipeline()
	pl.Get(ctx, "k1")
	pl.Get(ctx, "k2")
	assert.That(t, pl.Flush(ctx) != nil).True()
	assert.Number(t, len(stub.sent)).Equal(2) // memory-only appends happen either way
	assert.Number(t, stub.flushes).Equal(0)   // the barrier refuses to flush
}

// answerStubConn answers every command with a server-side reply error, the way
// a real connection does for a WRONGTYPE.
type answerStubConn struct{ redis.Conn }

func (*answerStubConn) DoContext(context.Context, string, ...any) (any, error) {
	return nil, redis.Error("WRONGTYPE Operation against a key holding the wrong kind of value")
}

func (*answerStubConn) ReceiveContext(context.Context) (any, error) { return nil, nil }

// TestReplyErrorIsAnAnswer pins the marker the governance layers settle on: a
// server-side reply error is the peer's definitive ANSWER, so the suspension
// tracker and the circuit breaker must not read it as endpoint-failure
// evidence. The caller still sees the protocol's own error through Unwrap, on
// both the single-command and the batch path.
func TestReplyErrorIsAnAnswer(t *testing.T) {
	ctx := context.Background()

	t.Run("single", func(t *testing.T) {
		cpool, err := connpool.NewPool(connpool.PoolConfig[redisConn]{
			Dial: func(context.Context, string) (redisConn, error) {
				return redisConn{conn: &answerStubConn{}, raw: &netConn{}}, nil
			},
			CloseConn: func(d redisConn) error { return d.conn.Close() },
		})
		if err != nil {
			t.Fatal(err)
		}
		p := gredis.NewClient(newGovernedRuntime(t, nil), gredis.ClientConfig{System: "redigo", Service: "svc"}, &terminal{cpool: cpool})

		_, err = p.Get(ctx, "k").Result()
		if err == nil {
			t.Fatal("GET: want the reply error")
		}
		if !chain.IsAnswerError(err) {
			t.Fatalf("GET error %v is not marked as an answer", err)
		}
		if _, ok := errors.AsType[redis.Error](err); !ok {
			t.Fatalf("GET error %v does not unwrap to redis.Error", err)
		}
	})

	t.Run("batch", func(t *testing.T) {
		stub := &pipelStubConn{out: []any{redis.Error("WRONGTYPE")}}
		cpool, err := connpool.NewPool(connpool.PoolConfig[redisConn]{
			Dial: func(context.Context, string) (redisConn, error) {
				return redisConn{conn: stub, raw: &netConn{}}, nil
			},
			CloseConn: func(d redisConn) error { return d.conn.Close() },
		})
		if err != nil {
			t.Fatal(err)
		}
		p := gredis.NewClient(newGovernedRuntime(t, nil), gredis.ClientConfig{System: "redigo", Service: "svc"}, &terminal{cpool: cpool})

		pl := p.Pipeline()
		g := pl.Get(ctx, "k")
		err = pl.Flush(ctx)
		if err == nil {
			t.Fatal("Flush: want the reply error as the batch outcome")
		}
		if !chain.IsAnswerError(err) {
			t.Fatalf("Flush error %v is not marked as an answer", err)
		}
		if _, serr := g.Result(); !chain.IsAnswerError(serr) {
			t.Fatalf("slot error %v is not marked as an answer", serr)
		}
	})
}
