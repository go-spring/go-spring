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

// client.go holds the starter's terminal — the raw go-redis client it runs
// on, its pool-metrics sampler, and the per-round/bare execution over it.
// The command path itself — interceptors, identity, executor loop, batch
// builder — is the family's, in cloud/redis.

package StarterGoRedis

import (
	"context"
	"errors"

	"github.com/redis/go-redis/v9"
	"go-spring.org/cloud/governance/dataplane/outbound/connpool"
	gredis "go-spring.org/cloud/redis"
)

// terminal is the starter's [gredis.Terminal]: run one command (or one whole
// batch) on the raw client for the endpoint the round addressed, staging the
// endpoint on the ctx so the driver's Dialer reads it (connpool.DialAddrFrom)
// and dials exactly that address.
type terminal struct {
	raw redis.UniversalClient
	// maxActive/maxIdle are the pool's configured ceilings, copied from the
	// options at construction — UniversalClient exposes no way to read them
	// back, and Stats reports them as the water levels' denominators.
	maxActive, maxIdle int
}

var _ gredis.Terminal = (*terminal)(nil)

// Close releases the driver resources: the pool-metrics callback first (no
// more samples past this point), then the raw client — including its
// connection pool. It is the terminal's recycle half; [gredis.Client.Close]
// calls it before the executor releases.
func (t *terminal) Close() error { return t.raw.Close() }

// Do runs one command on the endpoint at addr. Process is exactly what Do
// does after building the command: it executes it through the client's hook
// chain (which this starter contributes nothing to). go-redis's miss sentinel
// is translated onto the family's [gredis.ErrNil] here, so the whole chain —
// classification, interceptors, caller — sees one word.
func (t *terminal) Do(ctx context.Context, addr string, b *gredis.CmdBase) error {
	argv := append([]any{b.Cmd()}, b.Args()...)
	v, err := t.raw.Do(connpool.WithDialAddr(ctx, addr), argv...).Result()
	if errors.Is(err, redis.Nil) {
		b.SetResult(nil, gredis.ErrNil)
		return gredis.ErrNil
	}
	// A transport failure is returned WITHOUT filling the command. The round
	// may be retried, and the command's final answer is written exactly once
	// by the governed wrapper after the whole chain returns (see
	// [gredis.Client.NewCommand]); writing here would leave a half-answer that
	// a later round supersedes. A miss is written above because it is final —
	// the chain classifies it as success, so no retry can replace it.
	if err != nil {
		return err
	}
	b.SetResult(v, nil)
	return nil
}

// Stats maps go-redis's pool accounting onto the family's snapshot: held =
// total minus idle, parked = idle, the acquire outcomes read straight off the
// driver's own counters (misses are dials go-redis initiated; it has no
// separate dial-failure word), and the ceilings from the terminal's copy of
// the options. A go-redis pool serves the addresses its topology knows (one dial
// target per client in single mode, the cluster's own node set in cluster
// mode), so endpoints is reported as one pool; the per-endpoint split the
// connpool-native drivers report does not exist under this driver's own
// pooling.
func (t *terminal) Stats() connpool.PoolStats {
	s := t.raw.PoolStats()
	return connpool.PoolStats{
		Active:    int(s.TotalConns) - int(s.IdleConns),
		Idle:      int(s.IdleConns),
		Endpoints: 1,
		MaxActive: t.maxActive,
		MaxIdle:   t.maxIdle,
		Hit:       uint64(s.Hits),
		Dialed:    uint64(s.Misses),
		Exhausted: uint64(s.Timeouts),
	}
}

// Batch runs the whole queue through go-redis's pipeliner on ONE connection to
// addr — the unit a policy retry re-runs — collecting the replies in send
// order. A miss lands as a nil reply in its slot, not a batch failure.
func (t *terminal) Batch(ctx context.Context, addr string, cmds []*gredis.CmdBase) error {
	actx := connpool.WithDialAddr(ctx, addr)
	pipe := t.raw.Pipeline()
	var ran []*redis.Cmd
	for _, c := range cmds {
		argv := append([]any{c.Cmd()}, c.Args()...)
		ran = append(ran, pipe.Do(actx, argv...))
	}
	// Exec's error is deliberately discarded (see the fill loop below): each
	// slot's own reply is the source of truth for both the command's answer
	// and the batch outcome.
	_, _ = pipe.Exec(actx)
	// Fill every slot from its own reply BEFORE deciding the batch outcome.
	// Pipelined's own error cannot drive this: it reports a miss as redis.Nil
	// (cmdsFirstErr does not filter it), and returning early on it would leave
	// every slot unanswered — the caller would then read
	// ErrPipelineNotFlushed for a batch that actually ran. A transport failure
	// is set on every slot by the driver, so it still surfaces below.
	var batchErr error
	for i, c := range cmds {
		v, verr := ran[i].Result()
		if errors.Is(verr, redis.Nil) {
			c.SetResult(nil, nil) // a miss is the command's nil reply
			continue
		}
		// A command's own error lands on THAT command, never on its
		// neighbours. The batch outcome is the first real error: a miss is
		// excluded because it is a slot answer, not a batch failure; the
		// executor needs the real one to classify and retry the whole batch.
		c.SetResult(v, verr)
		if verr != nil && batchErr == nil {
			batchErr = verr
		}
	}
	return batchErr
}
