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

// conn.go owns the layer below redigo's protocol: the transport the driver
// dials itself. redigo installs a static per-operation write deadline and never
// sees the round's context; the wrapper here caps that deadline at the round's,
// so a blocked write cannot outlive the governed budget.

package StarterRedigo

import (
	"context"
	"net"
	"time"

	"github.com/gomodule/redigo/redis"
)

// redisConn is the pool element. It keeps both halves of one connection: the
// redigo protocol connection (Do/Send/Flush/Receive, context-aware) and the
// transport beneath it (the write-deadline cap). The terminal publishes the
// round's deadline on raw before any command.
type redisConn struct {
	conn redis.Conn
	raw  *netConn
}

// netConn is the transport connection beneath redigo's protocol layer. redigo
// calls SetWriteDeadline(now + writeTimeout) on every Send/Flush; this wrapper
// answers with the earlier of that and the round's deadline, so a write blocked
// in the kernel still returns when the governed budget ends.
//
// It sits UNDER TLS (redigo wraps it in a tls.Conn) and tls.Conn forwards
// deadline changes down to it, so TLS traffic is capped the same way.
type netConn struct {
	net.Conn

	// writeDeadline is the round's absolute WRITE deadline, the ceiling
	// redigo's per-operation deadline is capped at; zero means none. Reads are
	// not bounded here — [redis.ConnWithContext] carries the round's context.
	//
	// Plain field, no lock: the terminal publishes it before the command starts
	// and the only other reader is redigo's I/O goroutine, created after the
	// publish (goroutine creation orders the write before the read). A finished
	// command either joins that goroutine or discards the connection, so no
	// reader outlives the next publish.
	writeDeadline time.Time
}

// SetWriteDeadline is the net.Conn hook redigo calls before each Send/Flush: the
// effective deadline is the earlier of redigo's and the round's.
func (c *netConn) SetWriteDeadline(t time.Time) error {
	if !c.writeDeadline.IsZero() && c.writeDeadline.Before(t) {
		t = c.writeDeadline
	}
	return c.Conn.SetWriteDeadline(t)
}

// applyWriteDeadline installs ctx's deadline as the write ceiling; a context
// without one clears it, leaving redigo's static write timeout as the bound.
// Every round calls this before its first I/O, so a parked connection is
// re-armed on reuse.
func (c *netConn) applyWriteDeadline(ctx context.Context) {
	dl, _ := ctx.Deadline() // a missing deadline leaves the zero value: no cap
	c.writeDeadline = dl
}
