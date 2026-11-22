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
	"crypto/tls"
	"errors"
	"time"

	"github.com/gomodule/redigo/redis"
	"go-spring.org/cloud/governance/dataplane/outbound/connpool"
	gredis "go-spring.org/cloud/redis"
)

// NewClient builds a complete Client — identity, connections and governance —
// in one phase. center carries the container's facilities (see
// [governance.Runtime]); the entry's ${discovery} label rides on the config
// (c.Discovery, already carrying the family default) and is resolved against
// center.Directory here. A stand-alone caller must supply a center holding a
// [resilience.Manager]: [governance.Runtime.ExecutorFor] is required, so a
// nil center is a construction error rather than running bare.

// terminal is the starter's [gredis.Terminal]: acquire a pooled connection
// for the endpoint the round addressed and run the command (or the whole
// batch) on it — do is the governed core's terminal, batch the pipeline
// terminal's. A connection that served cleanly is parked; one whose command
// failed in a way that leaves it suspect is discarded.
type terminal struct {
	// cpool is the per-endpoint connection pool a round acquires from.
	cpool *connpool.Pool[redis.Conn]
}

var _ gredis.Terminal = (*terminal)(nil)

// Stats reports the pool's live accounting (held, parked and endpoint count).
func (t *terminal) Stats() connpool.PoolStats { return t.cpool.Stats() }

// Close tears the pool down: every idle connection is closed and later
// acquires fail fast. It is the terminal's recycle half;
// [gredis.Client.Close] calls it before the executor releases.
func (t *terminal) Close() error { return t.cpool.Close() }

// Do acquires a connection for addr and runs one command on it, translating
// redigo's miss sentinel onto the family's [gredis.ErrNil] so the whole chain
// — classification, interceptors, caller — sees one word.
func (t *terminal) Do(ctx context.Context, addr string, b *gredis.CmdBase) error {
	ref, err := t.cpool.Acquire(ctx, addr)
	if err != nil {
		return err
	}
	// Prefer the ctx-aware path so the round's deadline reaches the wire.
	raw := ref.Raw()
	var reply any
	if c, ok := raw.(redis.ConnWithContext); ok && ctx != nil && ctx != context.Background() {
		reply, err = c.DoContext(ctx, b.Cmd(), b.Args()...)
	} else {
		reply, err = raw.Do(b.Cmd(), b.Args()...)
	}
	if errors.Is(err, redis.ErrNil) {
		err = gredis.ErrNil
	}
	if err != nil {
		ref.Close()
	} else {
		ref.Release()
	}
	b.SetResult(reply, err)
	return err
}

// Batch runs the whole queue as ONE call on ONE pooled connection for addr —
// every command written, every reply read in send order. A miss lands as a
// nil reply in its slot, and a server-side command error lands on that
// command rather than on the batch: the connection stays healthy, later
// replies are still read, and their slots still filled. Only a transport
// failure makes the connection suspect and fails the whole batch — the unit a
// policy retry re-runs.
func (t *terminal) Batch(ctx context.Context, addr string, cmds []*gredis.CmdBase) error {
	ref, err := t.cpool.Acquire(ctx, addr)
	if err != nil {
		return err
	}
	rc := ref.Raw()
	for _, c := range cmds {
		if err := rc.Send(c.Cmd(), c.Args()...); err != nil {
			ref.Close()
			return err
		}
	}
	if err := rc.Flush(); err != nil {
		ref.Close()
		return err
	}
	// Fill every slot and derive the batch outcome from the replies: a miss is
	// a slot answer, and one command's server-side error must not cost its
	// neighbours theirs. Only a transport error — where the stream position is
	// unknown — aborts the batch and leaves the remaining slots to the wrapper.
	var batchErr error
	for _, c := range cmds {
		r, err := rc.Receive()
		if errors.Is(err, redis.ErrNil) {
			c.SetResult(nil, nil) // a miss is a nil reply, not a batch failure
			continue
		}
		if err != nil {
			if _, ok := err.(redis.Error); ok {
				// A server-side command error is a normal reply for THIS
				// command; the connection stays healthy and the remaining
				// replies are still read.
				c.SetResult(nil, err)
				if batchErr == nil {
					batchErr = err
				}
				continue
			}
			ref.Close()
			return err
		}
		c.SetResult(r, nil)
	}
	ref.Release()
	return batchErr
}

// dialRaw builds the pool's dial function: TLS, credentials, timeouts and the
// SELECT of the configured logical DB. It dials exactly the address it is
// handed — the chain's addressing stage chose it — and its failure returns
// marked as a connect error by the connpool, where the chain's settlement
// reads it.
func dialRaw(c Config, tlsConfig *tls.Config) func(ctx context.Context, addr string) (redis.Conn, error) {
	return func(ctx context.Context, addr string) (redis.Conn, error) {
		opts := []redis.DialOption{
			redis.DialPassword(c.Password),
			redis.DialConnectTimeout(c.Pool.DialTimeout),
			// The socket legs are NOT configurable, and redigo ships no
			// default of its own (a zero read timeout reads unbounded): they
			// are written out as the transport-side floor — a governed call's
			// ctx deadline overrides them, so they only bound a call every
			// policy layer stayed silent on.
			redis.DialReadTimeout(3 * time.Second),
			redis.DialWriteTimeout(3 * time.Second),
		}
		if c.Username != "" {
			opts = append(opts, redis.DialUsername(c.Username))
		}
		if tlsConfig != nil {
			opts = append(opts,
				redis.DialUseTLS(true),
				redis.DialTLSConfig(tlsConfig),
				redis.DialTLSSkipVerify(c.TLS.InsecureSkipVerify),
			)
		}
		conn, err := redis.DialContext(ctx, "tcp", addr, opts...)
		if err != nil {
			return nil, err
		}
		if c.DB != 0 {
			if _, err = conn.Do("SELECT", c.DB); err != nil {
				_ = conn.Close()
				return nil, err
			}
		}
		return conn, nil
	}
}
