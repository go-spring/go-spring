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

// Package redis is the redis family's shared client: the ONE governed command
// implementation the redis-family starters expose, so the behavior (interceptor
// composition, identity declaration, miss semantics) exists once and cannot
// drift between drivers.
//
// The split of labor: this package owns the command path — the interceptor
// chains, the operation identity, the executor loop, the batch builder. A
// starter owns everything driver-shaped: construction, configuration,
// connection management, and the [Terminal] — the per-round seam that, handed
// the round's endpoint address, executes one command or one batch on it and
// translates the driver's native miss onto [ErrNil].
package redis

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"go-spring.org/cloud/governance/dataplane/outbound"
	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	"go-spring.org/cloud/governance/dataplane/outbound/connpool"
	"go-spring.org/cloud/governance/dataplane/outbound/loadbalance"
	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
	balancer "go-spring.org/cloud/loadbalance"
	"go-spring.org/cloud/traffic"
	"go-spring.org/log"
)

// accessTag is the family's static access-log tag, registered once at package
// init so logger config can address it (_app_redis_access) — one tag for every
// redis starter. See [log.RegisterTag].
var accessTag = log.RegisterAppTag("redis", "access")

// ErrNil is the family's miss sentinel: a GET on an absent key, and any other
// "key not found" outcome, surfaces as errors.Is(err, ErrNil). A terminal
// translates its driver's native nil error (redigo's redis.ErrNil) onto it, so family-generic code needs exactly one sentinel to
// know.
var ErrNil = errors.New("redis: nil")

// ErrPipelineNotFlushed is what [Cmd.Result] returns on a command built by a
// pipeline before [Pipeline.Flush] ran: the batch has not executed, so the
// command holds no answer yet.
var ErrPipelineNotFlushed = errors.New("redis: pipeline command not flushed")

// ErrNotSent is the answer of a pipelined command the batch never wrote to the
// wire. A terminal may send one batch in several chunks on the connection; a
// failure in one chunk stops the batch there, and the commands of every chunk
// after it hold this error: unlike the failed chunk's own commands — which may
// have executed and carry the failure itself — these certainly did not run,
// so a caller resending them repeats nothing.
var ErrNotSent = errors.New("redis: pipeline command not sent")

// CommandHandler runs one Redis command on its [CmdBase] carrier: layers may
// fill the answer and return without calling next to short-circuit. A layer
// may rewrite an ARGUMENT in place through [CmdBase.SetArg]; the command word
// is read-only — a layer never changes what the command IS.
// The endpoint a round addresses is NOT a parameter — it rides the ctx as the
// staged round; only the terminal reads it.
type CommandHandler func(ctx context.Context, b *CmdBase) error

// CommandInterceptor wraps a [CommandHandler] with additional behavior — the
// onion/chain model, the same shape as grpc's Interceptor. A layer may:
//   - run code before and after next (observe timing, mutate the reply, ...),
//   - rewrite the ctx it passes to next (deadline, request metadata),
//   - rewrite an argument in place via [CmdBase.SetArg] (a key prefix, ...),
//   - or return WITHOUT calling next to short-circuit (e.g. a local-cache hit
//     that must neither start a span nor consume a breaker permit).
//
// It may NOT rewrite the command word: a command's word is fixed when it is
// built, and an interceptor that changed it would silently turn one operation
// into another. An in-place change keeps [CmdBase.KeyPos] valid; a layer
// must not insert or remove words, which would shift positions.
//
// Because user layers sit outside the executor, a short-circuit does NOT count
// toward the circuit breaker / rate limiter and does not emit a span; an
// observer-style layer that wants the command to count must call next.
//
// Compose via [Client.Use]; each registration wraps the layers already there,
// so the LAST registered interceptor is the OUTERMOST layer.
type CommandInterceptor func(next CommandHandler) CommandHandler

// BatchHandler runs one whole batch — every queued command, one governed
// execution — filling each [CmdBase]'s answer and returning the overall
// error. It is the batch path's counterpart of [CommandHandler]. A miss (a
// GET on an absent key) arrives as the command's nil reply, not an error.
type BatchHandler func(ctx context.Context, cmds []*CmdBase) error

// BatchInterceptor wraps a [BatchHandler] with additional behavior — the
// batch path's counterpart of [CommandInterceptor]. A layer sees the WHOLE
// batch (observe the commands, log the batch) and may short-circuit by
// returning replies without calling next. As with single commands, it may
// rewrite an entry's arguments in place via [CmdBase.SetArg], but must not add,
// drop or reorder entries, nor change a command word: the batch is what the
// caller built. Compose via [Client.UseBatch]; each registration wraps the
// layers already there, so the LAST registered interceptor is the OUTERMOST
// layer.
type BatchInterceptor func(next BatchHandler) BatchHandler

// Terminal is the per-round seam a starter implements: handed the address the
// round's addressing stage picked, execute one command or one whole batch on
// it. It is called once per ROUND — a policy retry re-invokes it against a
// (possibly different) address — so it must be stateless across rounds.
//
// Miss semantics are the terminal's contract: Do surfaces a miss as [ErrNil];
// Batch leaves a nil reply in the command's slot. Everything else — retries,
// breaker, emission — happens above, in [Client].
type Terminal interface {
	// Do runs one command on the endpoint at addr — the endpoint a governed
	// round's addressing stage picked, handed in by [Client.handle] from inside
	// chain.Run — and fills the command's answer ([CmdBase.SetResult]). A
	// miss fills and returns errors.Is(err, ErrNil).
	Do(ctx context.Context, addr string, b *CmdBase) error

	// Batch runs the whole batch on ONE connection to addr — the unit a
	// policy retry re-runs — filling each command's answer; a miss fills
	// the command's nil reply. The returned error is the batch's own failure
	// — a transport error, or the first real command error — used for
	// classification and retry; a miss is excluded because it is a slot
	// answer, not a batch failure. Per-command outcomes also live on the
	// commands.
	Batch(ctx context.Context, addr string, cmds []*CmdBase) error

	// Stats reports the live accounting of the terminal's connection pool —
	// held, parked, endpoints — so every driver's pool reads one way. A
	// driver whose pool reports different counters maps them here.
	Stats() connpool.PoolStats

	// Close releases the driver resources the terminal runs on — the raw
	// client, its pool, any samplers. It is the recycle half of the seam: the
	// resources a starter's driver built to execute rounds are released by the
	// same object that owns them. [Client.Close] calls it at most once, before
	// the executor releases; after Close, every acquire must fail fast.
	Close() error
}

// Client is the family's governed client: the interceptor chains, the
// operation identity and the executor loop around a starter's [Terminal]. A
// starter's client EMBEDS it and adds driver-specific construction, lifecycle
// and any extra escape hatch its driver needs.
type Client struct {
	// Commands is the typed command surface (Get, Set, ZAdd, ...): one
	// registration, built around this client as its sink.
	Commands

	exec         chain.Executor     // the executor every command runs under
	system       string             // the system word on the executor and each operation's db.system
	serviceLabel string             // the service key exec scopes limiter/breaker state by
	prop         traffic.Propagator // the process traffic convention, read when an operation is built
	retryWrites  bool               // opt-in: allow governance retries on write commands
	terminal     Terminal           // the starter's per-round execution seam
	// picker is the addressing surface [Client.Probe] runs on directly — the
	// probe's own road, bypassing the governed executor the way Envoy's health
	// checker bypasses the filter chain (see [Client.Probe]).
	picker loadbalance.Picker

	// cmdHandler is the COMPLETE single-command chain: the governed core
	// [Client.handle], wrapped by the user interceptors as they register
	// (each [Client.Use] wraps the ones already there, so the last registered
	// is the outermost). Never rebuilt on the command path.
	cmdHandler CommandHandler
	// batchHandler is the COMPLETE batch chain: [Client.handleBatch] wrapped by the
	// batch interceptors as they register (see [Client.UseBatch]) — the batch
	// counterpart of cmdHandler, never rebuilt on the Flush path.
	batchHandler BatchHandler

	// closeOnce makes Close idempotent for every terminal, including a custom
	// driver whose own Close is not.
	closeOnce sync.Once
	closeErr  error
}

// ClientConfig is the per-instance wiring a starter hands the family
// constructor beyond the runtime: everything its configuration owns. The
// runtime-supplied halves — the executor, the traffic convention, the pool
// observer — the constructor pulls from rt itself.
type ClientConfig struct {
	// System is the system word that scopes this client's spans, metrics and
	// access log ("redis", "redigo"): it is both the executor's system label
	// and the db.system of every operation this client declares.
	System string

	// Service is the service label: the governance scope (limiter, breaker,
	// the timeout/retry document's rules) and the pool-metrics identity.
	Service string

	// Picker is the endpoint selection the governed rounds and [Client.Probe]
	// address through; it must be non-nil (a fixed-address client supplies a
	// static pool from cloud/governance/dataplane/outbound/loadbalance).
	Picker loadbalance.Picker

	// Pool is the instance's shared pool block. [NewClient] reads nothing from
	// it: pool metrics are registered under [ClientConfig.Service] when the
	// runtime carries a pool observer, and the field is carried for drivers that
	// map the block onto a native pool.
	Pool connpool.Settings

	// RetryWrites lifts the no-retry guard on write commands (and on a pipeline
	// containing any write). Off by default: a governance retry re-runs the
	// command, so a write whose reply was lost could execute twice. Turn it on
	// only for writes made idempotent by the caller, and own that guarantee.
	RetryWrites bool

	// The embedded [resilience.TimeoutRetry] is the instance's static
	// timeout/retry baseline, handed to the governance channel at
	// construction (see [resilience.Manager.Wrap]).
	resilience.TimeoutRetry
}

// NewClient assembles the governed client over a starter's terminal: it pulls
// the executor from rt ([outbound.Runtime.ExecutorFor] — which panics
// without a resilience manager, so a client can never silently exist
// unprotected), reads rt's traffic convention, and — when rt carries a pool
// observer — registers the terminal's Stats snapshot under the service label. That registration is THE one place
// pool metrics are wired, so a starter cannot forget it; the client releases
// nothing — the observer ends every registration at shutdown (see
// [connpool.Observer]).
func NewClient(rt *outbound.Runtime, cfg ClientConfig, terminal Terminal) *Client {
	c := &Client{
		exec:         rt.ExecutorFor(cfg.System, cfg.Service, cfg.Picker, cfg.TimeoutRetry),
		system:       cfg.System,
		serviceLabel: cfg.Service,
		prop:         rt.Traffic,
		retryWrites:  cfg.RetryWrites,
		terminal:     terminal,
		picker:       cfg.Picker,
	}
	if rt.PoolObserver != nil {
		rt.PoolObserver.RegisterPool(cfg.Service, terminal.Stats)
	}
	// The governed core is the base handler; every user layer wraps it from
	// the outside as it registers (see [Client.Use]).
	c.cmdHandler = c.handle
	c.batchHandler = c.handleBatch
	// The typed surface builds its carriers through the same public constructor,
	// so the client binding exists in one place.
	c.Commands = Commands{newCmd: c.NewCommand}
	return c
}

// Use adds per-command interceptors to this client. Every command run
// afterwards goes through them outermost (the LAST added runs outermost),
// ahead of the built-in observe span and resilience executor — so a layer may
// short-circuit without starting a span or consuming a breaker permit, rewrite
// the ctx it forwards, rewrite an argument via [CmdBase.SetArg], or simply
// observe the outcome. It may not change the command word. Call this from a
// bean's Init on the injected client; it reads the client's live state, so
// interceptors added after construction apply to commands issued later.
func (c *Client) Use(i ...CommandInterceptor) {
	for _, layer := range i {
		c.cmdHandler = layer(c.cmdHandler) // each registration wraps the ones already there
	}
}

// UseBatch registers batch interceptors — the pipeline counterpart of
// [Client.Use]. Each registration wraps the layers already there (the LAST
// registered is the outermost), and a Flush outside a governed call
// short-circuits through them exactly as a single command does through Use.
func (c *Client) UseBatch(i ...BatchInterceptor) {
	for _, layer := range i {
		c.batchHandler = layer(c.batchHandler)
	}
}

// Close tears the client down completely: the terminal's driver resources
// first (raw client, pool, samplers), then the resilience executor. A
// starter's Close/Destroy — its bean destroy method — delegates here; there
// is no separate per-starter teardown order to keep straight.
//
// The client is a shared bean: the container closes it once through the bean's
// destroy hook, and application code must not call Close. After Close every
// command fails fast with the terminal's closed error (the built-in drivers
// return [connpool.ErrPoolClosed] wrapped as a ResourceError). Close is
// idempotent: repeated or concurrent calls run the teardown once and return
// the same result.
func (c *Client) Close() error {
	c.closeOnce.Do(func() {
		// An addressing surface that registered itself outside the client — a
		// discovery-routed load-balance chain — is detached here, so a rebuilt
		// client can take the service label again.
		if r, ok := c.picker.(interface{ Release() }); ok {
			r.Release()
		}
		err := c.terminal.Close()
		if e := c.exec.Close(); err == nil {
			err = e
		}
		c.closeErr = err
	})
	return c.closeErr
}

// Stats reports the live accounting of the underlying connection pool. It is
// the family surface over [Terminal.Stats] — the same numbers whether the
// driver beneath is redigo.
func (c *Client) Stats() connpool.PoolStats { return c.terminal.Stats() }

// NewCommand builds a command carrier for this client — a module command, or
// one the typed surface does not cover. Declare its key positions with
// [CmdBase.WithKeyPos] / [CmdBase.WithWriteKeyPos], then wrap and run it:
//
//	v, err := redis.NewCmd[string](ctx, c.NewCommand("GET", "k")).Result()
//
// Go methods cannot declare their own type parameters, so this returns the
// untyped carrier; [NewCmd] and [Scan] are the generic entry points.
func (c *Client) NewCommand(cmd string, args ...any) *CmdBase {
	b := &CmdBase{cmd: cmd, args: args}
	b.handle = func(ctx context.Context, cb *CmdBase) {
		if err := c.cmdHandler(ctx, cb); err != nil && !cb.done {
			cb.SetResult(nil, err) // a rejection never reached the terminal
		}
	}
	return b
}

// probeTimeout bounds the probe's own wait, independent of the instance's
// call-timeout baseline: the platform asking (a kubelet's timeoutSeconds, a
// readiness gate) has a deadline of its own, and an answer slower than the
// questioner's deadline is no answer at all. One second, Envoy's active
// health-check magnitude. The deadline tightens the terminal's I/O deadlines
// too, so a probe that fires it lands as an I/O timeout — evidence against
// the endpoint, not a caller abort.
const probeTimeout = time.Second

// Probe runs the client's health check: one PING, one endpoint, one second.
// It does NOT run the governed executor — the exemption is by construction,
// not by layers agreeing to look away: a tight limiter or an open circuit
// cannot report a live client as dead, a fault exercise cannot unbalance the
// instance serving it, and probe traffic is absent from the family metrics
// rather than filtered out of them. This is Envoy's shape — the health
// checker's requests are never passed to the filters. What the probe DOES
// exercise is the physical road a business round ends on: the pick, the
// shared pool, the terminal — which is what makes its answer evidence. The
// settle that follows ([chain.Peer.Complete]) is the probe's only side
// effect: an ordinary round's evidence, weighed by outcome like any other's.
//
// The path is not claimable by application code: an application PING through
// [Client.NewCommand] stays an ordinary governed call.
func (c *Client) Probe(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	peer, err := c.picker.Pick(ctx, balancer.PickInfo{}, nil)
	if err != nil {
		return err
	}
	b := c.NewCommand("PING")
	err = c.terminal.Do(ctx, peer.Addr, b)
	peer.Complete(ctx, err)
	return err
}

// handle is the governed core of the single-command chain: it builds the
// command's identity and runs one round per executor attempt, the terminal
// filling the command's answer. User layers registered via [Client.Use] wrap
// AROUND this method.
func (c *Client) handle(ctx context.Context, b *CmdBase) error {
	_, err := chain.Run(ctx, c.exec, c.operation(ctx, b),
		func(attemptCtx context.Context, peer chain.Peer) (struct{}, error) {
			return struct{}{}, c.terminal.Do(attemptCtx, peer.Addr, b)
		},
		chain.AsSuccess(ErrNil),
	)
	return err
}

// handleBatch is the governed core of the batch chain — [Client.handle]'s batch
// counterpart: the whole queue runs as ONE governed call under the
// "pipeline" operation identity, the terminal filling every command. A
// batch-level error (the whole call failed) fills every still-pending
// command, so no command is left answerless. User layers registered via
// [Client.UseBatch] wrap AROUND this method.
func (c *Client) handleBatch(ctx context.Context, cmds []*CmdBase) error {
	_, err := chain.Run(ctx, c.exec, c.pipelineOperation(ctx, cmds),
		func(attemptCtx context.Context, peer chain.Peer) (struct{}, error) {
			return struct{}{}, c.terminal.Batch(attemptCtx, peer.Addr, cmds)
		},
		chain.AsSuccess(ErrNil),
	)
	if err != nil {
		for _, b := range cmds {
			if !b.done {
				b.SetResult(nil, err)
			}
		}
	}
	return err
}

// operation is the semantic identity of one redis command. The span is named
// after the command lowercased (the family's db.operation convention); the
// command summary — the command as written plus its first argument, usually
// the key — rides in Detail rather than Attrs: keys are drawn from an open
// set, so as a metric label one would multiply the series without bound.
// Detail reaches the span and the log, never a label. A command with no
// argument carries no detail at all, which is also what levelled its success
// log at Info.
//
// PING still declares its identity — it is a real call with its own action
// word — but its success line is levelled out of the everyday log: it fires
// on every application health probe, so an Info line for it is pure noise.
// Its span/metrics still emit; only the success line drops to Debug. This is
// the single place that decision is made. ([Client.Probe] itself never gets
// here — it bypasses the governed path, so an internal probe emits nothing
// at all.)
//
// serviceLabel names the client the command runs on — the fault layer matches
// its rules on it — so the operation returned is complete.
func (c *Client) operation(ctx context.Context, b *CmdBase) chain.Operation {
	cmd, args := b.cmd, b.args
	// The command summary is the command name plus the first argument
	// (typically the key); [chain.DBOp] bounds it on a rune boundary. The
	// full argument list is intentionally not logged: keys are enough to
	// locate an op, and values may be sensitive or large.
	stmt := ""
	if len(args) > 0 {
		stmt = fmt.Sprintf("%s %v", cmd, args[0])
	}
	op := chain.DBOp(ctx, c.prop, c.system, strings.ToLower(cmd), stmt)
	op.Service = c.serviceLabel
	op.Request.Action = cmd
	op.Observe.Log.Tag = accessTag
	// A write is not idempotent: a governance retry re-runs the command, so it
	// runs once unless the instance opted in with retry-writes.
	op.NoRetry = !c.retryWrites && !readOnlyCommand(cmd)
	if strings.EqualFold(cmd, "PING") {
		op.Observe.Log.QuietSuccess = true
	}
	return op
}

// pipelineOperation is the semantic identity of a pipelined batch: a pipeline
// is not one command and carries no single argument, so its name is the
// literal "pipeline" and it declares no detail — which levels its success log
// at Info. A batch containing any write is non-idempotent as a whole and is
// guarded like a single write.
func (c *Client) pipelineOperation(ctx context.Context, cmds []*CmdBase) chain.Operation {
	op := chain.DBOp(ctx, c.prop, c.system, "pipeline", "")
	op.Service = c.serviceLabel
	op.Observe.Log.Tag = accessTag
	if !c.retryWrites {
		for _, b := range cmds {
			if !readOnlyCommand(b.cmd) {
				op.NoRetry = true
				break
			}
		}
	}
	return op
}

// readOnlyCommand reports whether a Redis command word is a pure read: safe to
// re-run after a transient failure. Anything not listed here (including a raw
// command from [Client.NewCommand]) is treated as a write and is not retried
// unless the instance set retry-writes — the safe default.
func readOnlyCommand(cmd string) bool {
	switch strings.ToUpper(cmd) {
	case "BITCOUNT", "BITFIELD_RO", "BITPOS", "DIGEST", "DUMP", "EXISTS", "EXPIRETIME",
		"GEODIST", "GEOHASH", "GEOPOS", "GEOSEARCH",
		"GET", "GETBIT", "GETRANGE",
		"HEXISTS", "HEXPIRETIME", "HGET", "HGETALL", "HKEYS", "HLEN", "HMGET", "HPTTL",
		"HRANDFIELD", "HSCAN", "HSTRLEN", "HTTL", "HVALS",
		"INFO", "KEYS", "LCS", "LINDEX", "LLEN", "LPOS", "LRANGE",
		"MGET", "OBJECT", "PEXPIRETIME", "PFCOUNT", "PING", "PTTL",
		"RANDOMKEY", "SCAN", "SCARD", "SDIFF", "SINTER", "SINTERCARD", "SISMEMBER",
		"SMEMBERS", "SMISMEMBER", "SORT_RO", "SRANDMEMBER", "SSCAN", "STRLEN", "SUBSTR",
		"SUNION", "TTL", "TYPE",
		"ZCARD", "ZCOUNT", "ZDIFF", "ZINTER", "ZINTERCARD", "ZLEXCOUNT", "ZMSCORE",
		"ZRANGE", "ZRANGEBYLEX", "ZRANGEBYSCORE", "ZRANK",
		"ZREVRANGE", "ZREVRANGEBYLEX", "ZREVRANGEBYSCORE", "ZREVRANK",
		"ZSCAN", "ZSCORE", "ZUNION":
		return true
	}
	return false
}

// Pipeline is a one-shot batch builder: its [Commands] queues every typed
// command built on it, and [Pipeline.Flush] executes the whole queue as ONE
// governed call.
type Pipeline struct {
	// Commands is the typed command surface, built around this pipeline as
	// its sink: every command method called on the pipeline queues here.
	Commands

	// client is the owning client: Flush runs its batch chain — the governed
	// core wrapped by whatever [Client.UseBatch] registered.
	client *Client
	// queue is the commands built on this pipeline, in build order.
	queue []*CmdBase
}

// Pipeline returns a one-shot batch builder over the client's batch chain
// (the governed core plus whatever [Client.UseBatch] registered): build
// commands on it with the typed methods —
//
//	pl := c.Pipeline()
//	g := pl.Get(ctx, "k1")
//	n := pl.Incr(ctx, "k2")
//	if err := pl.Flush(ctx); err != nil { ... }
//	v, err := g.Result()
//
// Flush executes the whole queue as ONE governed call (one round, one peer,
// one span — the single execution point, where a policy retry re-runs the
// whole batch) and hands every command its answer; a command's Result reads
// that answer, or reports [ErrPipelineNotFlushed] when Flush has not run. A
// miss lands as the command's [ErrNil]. Single commands ([Client.NewCommand]) and
// batches are fully separate paths with separate interceptor chains: a batch
// runs the governed core wrapped by whatever UseBatch registered (the
// per-command layers of Use never see it). A batch containing
// non-idempotent commands must not be retried by policy — the caller owns
// that declaration. A Pipeline is not safe for concurrent use; build one
// per batch.
func (c *Client) Pipeline() *Pipeline {
	pl := &Pipeline{client: c}
	pl.Commands = Commands{newCmd: pl.NewCommand}
	return pl
}

// NewCommand builds a carrier and queues it for the next [Pipeline.Flush] —
// the batch counterpart of [Client.NewCommand]. It takes no ctx: Flush's ctx
// bounds the whole batch. Declare key positions with [CmdBase.WithKeyPos] /
// [CmdBase.WithWriteKeyPos]; the answer arrives when Flush runs.
func (pl *Pipeline) NewCommand(cmd string, args ...any) *CmdBase {
	b := &CmdBase{cmd: cmd, args: args}
	b.handle = func(ctx context.Context, cb *CmdBase) {
		cb.SetResult(nil, ErrPipelineNotFlushed)
	}
	pl.queue = append(pl.queue, b)
	return b
}

// Flush executes every command built on the pipeline as one governed call;
// the batch fills each command's answer, a batch-level error fills every
// still-pending one. ctx bounds the whole batch — its deadline reaches the
// wire and its span links the batch to the caller's trace. An empty queue is a
// no-op.
//
// A pipeline is flushed once: the queue is not consumed, so a second Flush
// re-sends the same commands. That is the caller's contract to keep — build
// one pipeline per batch.
//
// A miss inside a batch arrives as a nil reply, which scans to T's ZERO value
// and not to [ErrNil] — a missing GET reads as "" and a missing ZSCORE as 0,
// indistinguishable from a real empty/zero answer. Use the single-command path
// where nil must be told apart from zero.
func (pl *Pipeline) Flush(ctx context.Context) error {
	if len(pl.queue) == 0 {
		return nil
	}
	return pl.client.batchHandler(ctx, pl.queue)
}
