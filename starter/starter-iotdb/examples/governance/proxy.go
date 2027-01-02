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

import (
	"bytes"
	"context"
	"net"
	"sync/atomic"
	"time"

	"go-spring.org/log"
	"go-spring.org/stdlib/goutil"
)

const slowDelay = 500 * time.Millisecond

// slowProxy forwards TCP to an IoTDB node and can delay a matching
// client->server chunk on demand. IoTDB has no sleep statement and its client
// library ignores context cancellation, so the proxy supplies the stalled
// exchange the timeout rule needs; the smoke toggles slow while calls run.
// Only chunks carrying marker are delayed, so session open stays fast.
// When abort is set, the stall ends by closing the connection instead of
// forwarding the chunk, which gives the client library a failing call after
// the governance budget has expired.
type slowProxy struct {
	target string
	marker []byte
	slow   atomic.Bool
	abort  atomic.Bool
}

func startSlowProxy(listen, target, marker string) *slowProxy {
	ln, err := net.Listen("tcp", listen)
	if err != nil {
		panic(err)
	}
	p := &slowProxy{target: target, marker: []byte(marker)}
	goutil.Go(log.RootFields(), func(ctx context.Context) {
		for {
			src, err := ln.Accept()
			if err != nil {
				return
			}
			goutil.Go(log.RootFields(), func(ctx context.Context) { p.serve(src) }, goutil.InheritCancel)
		}
	}, goutil.InheritCancel)
	return p
}

func (p *slowProxy) setSlow(on bool)  { p.slow.Store(on) }
func (p *slowProxy) setAbort(on bool) { p.abort.Store(on) }

func (p *slowProxy) serve(src net.Conn) {
	dst, err := net.Dial("tcp", p.target)
	if err != nil {
		_ = src.Close()
		return
	}
	goutil.Go(log.RootFields(), func(ctx context.Context) {
		defer src.Close()
		defer dst.Close()
		pipe(dst, src, &p.slow, &p.abort, p.marker)
	}, goutil.InheritCancel)
	defer src.Close()
	defer dst.Close()
	pipe(src, dst, nil, nil, nil)
}

// pipe copies src to dst. delay, when non-nil, holds a chunk carrying marker
// while slow is set; clearing slow releases the hold so queued bytes flush
// promptly. abort, when set, returns instead of forwarding the held chunk,
// which closes the connection.
func pipe(dst, src net.Conn, delay, abort *atomic.Bool, marker []byte) {
	buf := make([]byte, 32*1024)
	var tail []byte
	for {
		n, err := src.Read(buf)
		if n > 0 {
			chunk := buf[:n]
			if delay != nil && len(marker) > 0 {
				window := make([]byte, 0, len(tail)+len(chunk))
				window = append(window, tail...)
				window = append(window, chunk...)
				if bytes.Contains(window, marker) {
					if hold(delay, abort) {
						return
					}
				}
				keep := len(marker) - 1
				if len(window) > keep {
					window = window[len(window)-keep:]
				}
				tail = window
			}
			if _, werr := dst.Write(chunk); werr != nil {
				return
			}
		}
		if err != nil {
			return
		}
	}
}

// hold waits out slowDelay while slow is set and reports whether the stalled
// chunk should be aborted instead of forwarded.
func hold(slow, abort *atomic.Bool) bool {
	if !slow.Load() {
		return false
	}
	deadline := time.Now().Add(slowDelay)
	for time.Now().Before(deadline) {
		if !slow.Load() {
			return false
		}
		time.Sleep(10 * time.Millisecond)
	}
	return abort.Load()
}
