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
	"net"
	"testing"
	"time"

	"go-spring.org/stdlib/testing/assert"
)

// deadlineConn records the last write deadline the protocol layer installed.
// Only SetWriteDeadline is exercised; the rest of net.Conn stays unused.
type deadlineConn struct {
	net.Conn
	write time.Time
}

func (d *deadlineConn) SetWriteDeadline(t time.Time) error { d.write = t; return nil }

// TestNetConnCapsWriteDeadline pins the transport-level budget: redigo's
// per-operation deadline is capped by the round's deadline, never extended by
// it, and clearing the cap restores redigo's own bound.
func TestNetConnCapsWriteDeadline(t *testing.T) {
	roundCtx, cancel := context.WithDeadline(context.Background(), time.Now().Add(time.Second))
	defer cancel()
	roundDeadline, ok := roundCtx.Deadline()
	assert.That(t, ok).True()

	base := &deadlineConn{}
	rc := &netConn{Conn: base}
	rc.applyWriteDeadline(roundCtx)

	// redigo asks for now+writeTimeout (3s); the round has ~1s left.
	redigoDeadline := time.Now().Add(3 * time.Second)
	assert.Error(t, rc.SetWriteDeadline(redigoDeadline)).Nil()
	assert.That(t, base.write.Equal(roundDeadline)).True() // capped

	// A deadline already earlier than the round's is left alone.
	earlier := time.Now().Add(10 * time.Millisecond)
	assert.Error(t, rc.SetWriteDeadline(earlier)).Nil()
	assert.That(t, base.write.Equal(earlier)).True()

	// No round deadline: redigo's own bound is the only one.
	rc.applyWriteDeadline(context.Background())
	assert.Error(t, rc.SetWriteDeadline(redigoDeadline)).Nil()
	assert.That(t, base.write.Equal(redigoDeadline)).True()
}
