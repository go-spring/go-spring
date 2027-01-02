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

// transport.go is the client's connection pool: net/http's own pool with the
// shared connpool.Settings mapped onto it, reporting its live accounting in
// the family's connpool.PoolStats.

package StarterS3

import (
	"context"
	"net"
	"net/http"
	"net/http/httptrace"
	"sync"
	"sync/atomic"
	"time"

	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	"go-spring.org/cloud/governance/dataplane/outbound/connpool"
)

// Transport is the client's HTTP connection pool. It is the "native pool
// translation" arm of the pool model — net/http keeps managing connections,
// this layer configures it and reads its state — as opposed to the family's
// own connpool.Pool, which a client without a vendor pool runs on.
//
// The mapping is the honest subset net/http offers:
//
//   - MaxActive → MaxConnsPerHost, the ceiling on connections to the
//     endpoint; a request beyond it waits for the next release.
//   - MaxIdle → MaxIdleConnsPerHost, the keep-alive depth; 0 parks nothing.
//   - MaxLifetime has no counterpart: net/http retires a connection by how
//     long it has sat IDLE (IdleConnTimeout, 90s here), never by total age, so
//     the knob is dropped rather than silently reinterpreted.
//
// Exhausted is not reported: a request held back by MaxConnsPerHost queues
// inside net/http silently, and there is no event to count.
//
// HTTP/2 is off: it multiplexes every request over one connection, so a
// per-host connection ceiling and per-connection accounting would both be
// fictions. S3 over HTTP/1.1 keep-alive is the shape the ceiling describes.
type Transport struct {
	*http.Transport

	pool   connpool.Settings
	dialer func(ctx context.Context, network, addr string) (net.Conn, error)

	mu         sync.Mutex
	conns      map[net.Conn]*connState // live connections, keyed by the counted connection
	active     int
	idle       int
	hit        atomic.Uint64
	dialed     atomic.Uint64
	dialFailed atomic.Uint64
}

// connState is one live connection's slot in the pool's accounting.
type connState struct {
	idle bool // parked on the idle stack, not taken again yet
}

// NewTransport builds the client's connection pool from the shared settings
// block. The base is net/http's default shape — environment proxy, a 30s dial
// with TCP keep-alive, a 10s TLS handshake — with the pool knobs replaced by
// the mapped ones. The global idle cap is left open so the per-host depth is
// the only idle limit.
func NewTransport(pool connpool.Settings) *Transport {
	dialer := &net.Dialer{
		Timeout:   30 * time.Second,
		KeepAlive: 30 * time.Second,
	}
	// The governed dial honors the round's connection budget: a blackholed
	// endpoint fails at connect-timeout instead of the 30s static dial cap
	// (which still applies when no budget is staged).
	dial := dialer.DialContext
	dialContext := func(ctx context.Context, network, addr string) (net.Conn, error) {
		if rd, has := chain.RoundFrom(ctx); has && rd.ConnectTimeout > 0 {
			var cancel context.CancelFunc
			ctx, cancel = context.WithTimeout(ctx, rd.ConnectTimeout)
			defer cancel()
		}
		return dial(ctx, network, addr)
	}
	t := &Transport{
		Transport: &http.Transport{
			Proxy:                 http.ProxyFromEnvironment,
			DialContext:           dialContext,
			TLSHandshakeTimeout:   10 * time.Second,
			IdleConnTimeout:       90 * time.Second,
			ExpectContinueTimeout: time.Second,
			MaxConnsPerHost:       pool.MaxActive,
			MaxIdleConnsPerHost:   idlePerHost(pool.MaxIdle),
		},
		pool:  pool,
		conns: make(map[net.Conn]*connState),
	}
	t.dialer = t.Transport.DialContext
	t.DialContext = t.dial
	return t
}

// dial is the transport's dial with the pool's cumulative acquire counters:
// a dialed connection and a failed one are counted where they happen, and the
// socket comes back counted so its close reaches the accounting.
func (t *Transport) dial(ctx context.Context, network, addr string) (net.Conn, error) {
	c, err := t.dialer(ctx, network, addr)
	if err != nil {
		t.dialFailed.Add(1)
		return nil, err
	}
	t.dialed.Add(1)
	return &countedConn{Conn: c, t: t}, nil
}

// RoundTrip runs the request with the pool's hooks attached. net/http reports
// connection hand-offs and parking only through the request's httptrace, so
// the live counters are read there; the trace composes with whatever trace
// the ctx already carries (minio's own request dump, an tracing exporter).
func (t *Transport) RoundTrip(req *http.Request) (*http.Response, error) {
	h := &requestTrace{t: t}
	ctx := httptrace.WithClientTrace(req.Context(), &httptrace.ClientTrace{
		GotConn:     h.gotConn,
		PutIdleConn: h.putIdleConn,
	})
	return t.Transport.RoundTrip(req.WithContext(ctx))
}

// requestTrace is one request's view of the pool: PutIdleConn carries no
// connection, so the request remembers the one it was handed and parks that
// one.
type requestTrace struct {
	t    *Transport
	conn net.Conn
}

// gotConn records a connection handed to the request: a fresh one joins the
// accounting as active, one taken off the idle stack moves to active, and a
// reuse is a hit.
func (h *requestTrace) gotConn(info httptrace.GotConnInfo) {
	c := counted(info.Conn)
	h.conn = c
	h.t.mu.Lock()
	defer h.t.mu.Unlock()
	s, ok := h.t.conns[c]
	if !ok {
		h.t.conns[c] = &connState{}
		h.t.active++
	} else if s.idle {
		s.idle = false
		h.t.idle--
		h.t.active++
	}
	if info.Reused {
		h.t.hit.Add(1)
	}
}

// putIdleConn parks the request's connection on the idle stack. A parking
// net/http refused is followed by the connection's close, which is counted
// there.
func (h *requestTrace) putIdleConn(err error) {
	if err != nil || h.conn == nil {
		return
	}
	h.t.mu.Lock()
	defer h.t.mu.Unlock()
	if s, ok := h.t.conns[h.conn]; ok && !s.idle {
		s.idle = true
		h.t.active--
		h.t.idle++
	}
}

// counted maps a connection as net/http reports it — possibly wrapped, a TLS
// layer over the dialed socket — back onto the counted connection the pool
// dialed, the one object every report of a connection agrees on. The two
// unwrap spellings in the standard library are followed until a layer names
// none; a connection that names no inner one is the key itself.
func counted(c net.Conn) net.Conn {
	for {
		switch u := c.(type) {
		case interface{ Unwrap() net.Conn }:
			if next := u.Unwrap(); next != nil {
				c = next
				continue
			}
		case interface{ NetConn() net.Conn }:
			if next := u.NetConn(); next != nil {
				c = next
				continue
			}
		}
		return c
	}
}

// close is the counted connection's report that net/http closed it — retired
// off the idle stack by the idle timeout or the idle depth, or broken. It
// leaves the accounting; a second report of the same close finds nothing.
func (t *Transport) close(c net.Conn) {
	t.mu.Lock()
	defer t.mu.Unlock()
	s, ok := t.conns[c]
	if !ok {
		return
	}
	if s.idle {
		t.idle--
	} else {
		t.active--
	}
	delete(t.conns, c)
}

// Stats reports the pool's live accounting in the family's shape.
func (t *Transport) Stats() connpool.PoolStats {
	t.mu.Lock()
	active, idle := t.active, t.idle
	endpoints := make(map[string]struct{}, len(t.conns))
	for c := range t.conns {
		if addr := c.RemoteAddr(); addr != nil {
			endpoints[addr.String()] = struct{}{}
		}
	}
	t.mu.Unlock()
	return connpool.PoolStats{
		Active:     active,
		Idle:       idle,
		Endpoints:  len(endpoints),
		MaxActive:  t.pool.MaxActive,
		MaxIdle:    t.pool.MaxIdle,
		Hit:        t.hit.Load(),
		Dialed:     t.dialed.Load(),
		DialFailed: t.dialFailed.Load(),
	}
}

// idlePerHost maps the shared idle depth onto net/http's knob: that one reads
// ZERO as "the default of 2" and a negative value as "park nothing", so the
// family's 0 (park nothing) must cross as -1.
func idlePerHost(maxIdle int) int {
	if maxIdle == 0 {
		return -1
	}
	return maxIdle
}

// countedConn is a dialed socket reporting its close to the pool.
type countedConn struct {
	net.Conn
	t *Transport
}

func (c *countedConn) Close() error {
	c.t.close(c)
	return c.Conn.Close()
}
