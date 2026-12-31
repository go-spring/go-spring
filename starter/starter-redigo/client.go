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

// client.go holds the starter's terminal — the per-endpoint connection pool
// it runs on — which [DefaultDriver.CreateClient] assembles and hands to the
// family client.
// The command path itself — interceptors, identity,
// executor loop, batch builder — is the family's, embedded from cloud/redis;
// what this file adds is everything redigo-shaped: the per-endpoint pool and
// the terminal that runs one command or one batch on a pooled connection.

package StarterRedigo

import (
	"context"
	"errors"

	"github.com/gomodule/redigo/redis"
	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	"go-spring.org/cloud/governance/dataplane/outbound/connpool"
	gredis "go-spring.org/cloud/redis"
	"go-spring.org/stdlib/errutil"
)

// terminal is the starter's [gredis.Terminal]: acquire a pooled connection
// for the endpoint the round addressed and run the command (or the whole
// batch) on it — do is the governed core's terminal, batch the pipeline
// terminal's. A connection that served cleanly is parked; one whose command
// failed in a way that leaves it suspect is discarded.
type terminal struct {
	// cpool is the per-endpoint connection pool a round acquires from.
	cpool *connpool.Pool[redisConn]
	// maxBatch is the most commands one batch write carries; a wider batch is
	// sent in consecutive chunks (see [terminal.Batch]). Zero means no limit.
	maxBatch int
}

var _ gredis.Terminal = (*terminal)(nil)

// Stats reports the pool's live accounting (held, parked and endpoint count).
func (t *terminal) Stats() connpool.PoolStats { return t.cpool.Stats() }

// Close tears the pool down: every idle connection is closed and later
// acquires fail fast. It is the terminal's recycle half;
// [gredis.Client.Close] calls it before the executor releases.
func (t *terminal) Close() error { return t.cpool.Close() }

// useConn acquires one pooled connection to addr and hands its ctx-aware view
// to fn. fn reports whether the connection is still REUSABLE: a normal outcome
// — success, a miss, a server-side reply error — releases it back to the pool,
// while a transport failure (the stream position is unknown) discards it.
//
// The connection MUST implement [redis.ConnWithContext]: the round's deadline
// reaches the wire only through DoContext/ReceiveContext, and a plain Do or
// Receive would silently drop it — precisely the governance guarantee this
// driver exists for. The driver dials exclusively through [redis.DialContext],
// whose connection implements the interface, so a connection without it is a
// contract violation, not a fallback case; it is rejected (as a LOCAL
// resource error, never peer evidence) instead of run without a deadline.
func (t *terminal) useConn(ctx context.Context, addr string,
	fn func(redis.ConnWithContext) (reusable bool, err error)) (err error) {
	ref, err := t.cpool.Acquire(ctx, addr)
	if err != nil {
		return err
	}
	d := ref.Raw()
	rc, ok := d.conn.(redis.ConnWithContext)
	if !ok {
		ref.Release() // the connection is healthy; only the contract is broken
		return chain.ResourceError(errutil.Explain(nil,
			"redigo: connection %T does not support ConnWithContext", d.conn))
	}
	// Publish this round's deadline on the transport below redigo: its Send and
	// Flush never see ctx, but their write deadline is capped by this one.
	d.raw.applyWriteDeadline(ctx)
	// A panic in fn must not leak the connection: the deferred settle discards
	// it (state unknown) while the panic propagates.
	reusable := false
	defer func() {
		if reusable {
			ref.Release()
		} else {
			ref.Discard()
		}
	}()
	reusable, err = fn(rc)
	return err
}

// Do runs one command on a connection for addr, translating a nil reply onto
// the family's [gredis.ErrNil] so the whole chain — classification,
// interceptors, caller — sees one word. redigo's DoContext reports a nil
// bulk/array reply as (nil, nil), while the family contract (and the go-redis
// driver before it) treats that as a miss.
func (t *terminal) Do(ctx context.Context, addr string, b *gredis.CmdBase) error {
	return t.useConn(ctx, addr, func(rc redis.ConnWithContext) (bool, error) {
		reply, err := rc.DoContext(ctx, b.Cmd(), b.Args()...)
		if err == nil && reply == nil {
			err = gredis.ErrNil
		}
		if errors.Is(err, redis.ErrNil) {
			err = gredis.ErrNil // a custom conn may surface the helper sentinel
		}
		// A server-side reply error (WRONGTYPE, ...) is a definitive answer:
		// the server is alive and serving, so the governance layers must not
		// read it as endpoint-failure evidence (see [chain.AnswerError]). The
		// caller still gets the protocol's own error through Unwrap.
		if err != nil && errors.As(err, new(redis.Error)) {
			err = chain.AnswerError(err)
		}
		// A miss and a server-side reply error are answers, not transport
		// failures: the connection stays in service. errors.As also catches
		// wrapped reply errors.
		reusable := err == nil ||
			errors.Is(err, gredis.ErrNil) ||
			errors.As(err, new(redis.Error))
		b.SetResult(reply, err)
		return reusable, err
	})
}

// Batch runs the whole queue as ONE call on ONE pooled connection for addr —
// every command written, every reply read in send order. A miss lands as a
// nil reply in its slot, and a server-side command error lands on that
// command rather than on the batch: the connection stays healthy, later
// replies are still read, and their slots still filled. Only a transport
// failure makes the connection suspect and fails the whole batch — the unit a
// policy retry re-runs.
//
// A batch wider than the instance's max batch size is sent in consecutive
// chunks on the same connection; the caller still sees one call, and a chunk
// is never reordered against another. A transport failure in one chunk stops
// the batch there and leaves three kinds of slot: the chunks before it keep
// the answers they got, the failing chunk's unanswered commands carry the
// failure itself (they may have executed), and every command after it holds
// [gredis.ErrNotSent]. The batch's outcome is still the transport failure.
//
// The round's context covers the READ half through [redis.ConnWithContext]: a
// deadline or cancellation while waiting for replies stops the batch. redigo
// exposes no context-aware Send/Flush, so the WRITE half is bounded by the
// connection's dial-time write timeout instead; a cancellation that races the
// flush surfaces on the first ReceiveContext, which fatals the connection.
func (t *terminal) Batch(ctx context.Context, addr string, cmds []*gredis.CmdBase) error {
	return t.useConn(ctx, addr, func(rc redis.ConnWithContext) (bool, error) {
		size := len(cmds)
		if t.maxBatch > 0 && t.maxBatch < size {
			size = t.maxBatch
		}
		var batchErr error // the first server-side command error, the batch outcome on a healthy connection
		for start := 0; start < len(cmds); start += size {
			end := min(start+size, len(cmds))
			transportErr, sent := sendChunk(ctx, rc, cmds[start:end], &batchErr)
			if transportErr != nil {
				// A chunk that reached the wire already answered its own
				// commands with the failure; only the chunks after it are
				// unsent. A chunk that never completed its flush has nothing
				// on the wire: its own commands are as unsent as the rest.
				if sent {
					start = end
				}
				for _, c := range cmds[start:] {
					c.SetResult(nil, gredis.ErrNotSent)
				}
				return false, transportErr
			}
		}
		return true, batchErr
	})
}

// sendChunk writes one chunk and reads its replies. It reports the TRANSPORT
// failure that aborted the chunk — nil when the chunk completed, whatever its
// commands answered — and whether the chunk reached the wire (Flush
// returned). The first server-side command error is recorded in batchErr as
// it is read; a miss is a slot answer. On a transport failure the chunk's
// unanswered commands already carry that failure.
func sendChunk(ctx context.Context, rc redis.ConnWithContext, chunk []*gredis.CmdBase, batchErr *error) (err error, sent bool) {
	// Every Send/Flush below runs on a connection whose write deadline is
	// capped at the round's deadline (see [netConn]), so a blocked write
	// cannot outlive the budget — no per-command polling is needed. The
	// Flush barrier still checks once: a spent budget should surface as
	// ctx's error, not as a later socket timeout.
	for _, c := range chunk {
		if err := rc.Send(c.Cmd(), c.Args()...); err != nil {
			return err, false
		}
	}
	if err := ctx.Err(); err != nil {
		return err, false
	}
	if err := rc.Flush(); err != nil {
		return err, false
	}
	// Fill every slot: one command's server-side error must not cost its
	// neighbours theirs. Only a transport error — where the stream position
	// is unknown — aborts the chunk.
	for i, c := range chunk {
		r, err := rc.ReceiveContext(ctx)
		if err != nil {
			if errors.As(err, new(redis.Error)) {
				// A server-side command error is a normal reply for THIS
				// command; the connection stays healthy and the remaining
				// replies are still read. Marked as an answer so the round's
				// settlement does not read it as endpoint evidence.
				err = chain.AnswerError(err)
				c.SetResult(nil, err)
				if *batchErr == nil {
					*batchErr = err
				}
				continue
			}
			// The commands from the failing read on may have executed: each
			// carries the failure, never "not sent".
			for _, c := range chunk[i:] {
				c.SetResult(nil, err)
			}
			return err, true
		}
		c.SetResult(r, nil)
	}
	return nil, true
}
