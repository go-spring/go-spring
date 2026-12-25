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

package main

// pool.go is a minimal connection pool that follows dynamic configuration
// without any refresh machinery of its own. The whole idea is in two places:
//
//   - Pool.Cfg is a single gs.Dync[PoolConfig]; one Value() call returns a
//     consistent snapshot of every knob, committed atomically by the framework.
//   - Every Conn remembers the PoolConfig it was dialed with. A connection is
//     retired when it is either too old (MaxConnAge) or its snapshot no longer
//     equals the current one. Nothing pushes changes into the pool; a config
//     refresh simply makes the next Get/Put decide differently.
//
// There is no OnChanged listener and no background goroutine: connections that
// are checked out keep serving with the config they were born with and are
// closed on return, so the old configuration drains within MaxConnAge.

import (
	"sync"
	"time"

	"go-spring.org/spring/gs"
)

// PoolConfig holds the knobs of the pool. It MUST stay comparable (no slices
// or maps): the pool uses != on two PoolConfig values as its "configuration
// version" check, and the compiler rejects a non-comparable field for us.
type PoolConfig struct {
	// MaxIdle is how many idle connections are kept for reuse.
	MaxIdle int `value:"${max-idle:=8}"`

	// MaxConnAge is the maximum lifetime of a connection, counted from the
	// moment it was dialed, regardless of how busy it has been.
	MaxConnAge time.Duration `value:"${max-conn-age:=30s}"`
}

// Conn stands in for a real network connection. Born and Cfg are fixed at dial
// time; closed is the only mutable part.
type Conn struct {
	ID     int        // sequential id, so a test can tell connections apart
	Born   time.Time  // when the connection was dialed
	Cfg    PoolConfig // snapshot of the pool config at dial time
	closed bool
}

// Close marks the connection unusable.
func (c *Conn) Close() {
	c.closed = true
}

// Pool is a fixed-size-free idle list guarded by a mutex. Its Cfg field is
// bound by the container under the "pool" prefix, so PoolConfig's own tags
// are relative to it: ${max-idle} means pool.max-idle.
type Pool struct {
	Cfg gs.Dync[PoolConfig] `value:"${pool}"`

	mu     sync.Mutex
	idle   []*Conn
	nextID int
}

// Get returns a live connection, reusing an idle one if it is neither too old
// nor stale, and dialing a fresh one otherwise. A freshly dialed connection
// always carries the current configuration, which is all "applying a config
// change" amounts to here.
func (p *Pool) Get() *Conn {
	cfg := p.Cfg.Value()

	p.mu.Lock()
	defer p.mu.Unlock()

	for len(p.idle) > 0 {
		c := p.idle[len(p.idle)-1]
		p.idle = p.idle[:len(p.idle)-1]
		if p.stale(c, cfg) {
			c.Close()
			continue
		}
		return c
	}

	p.nextID++
	return &Conn{ID: p.nextID, Born: time.Now(), Cfg: cfg}
}

// Put returns a connection to the pool. Stale connections, and anything beyond
// MaxIdle, are closed instead of kept, so shrinking pool.max-idle takes effect
// lazily as connections come back.
func (p *Pool) Put(c *Conn) {
	cfg := p.Cfg.Value()

	p.mu.Lock()
	defer p.mu.Unlock()

	if p.stale(c, cfg) || len(p.idle) >= cfg.MaxIdle {
		c.Close()
		return
	}
	p.idle = append(p.idle, c)
}

// stale reports whether c must not be reused. It is checked against the cfg
// snapshot the caller just read, so one Get/Put sees one consistent config.
func (p *Pool) stale(c *Conn, cfg PoolConfig) bool {
	return time.Since(c.Born) >= cfg.MaxConnAge || c.Cfg != cfg
}
