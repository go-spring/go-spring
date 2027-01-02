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

// slowProxy forwards TCP to a Cassandra node and can delay client->server
// bytes on demand. CQL has no sleep statement, so the proxy supplies the slow
// operation the timeout rule needs; the smoke toggles slow while calls run.
// An empty marker delays every chunk while slow is set (gocql may reuse a
// prepared statement, so the SQL text is not always on the wire); a non-empty
// marker delays only matching chunks.
type slowProxy struct {
	target string
	marker []byte
	slow   atomic.Bool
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

func (p *slowProxy) setSlow(on bool) { p.slow.Store(on) }

func (p *slowProxy) serve(src net.Conn) {
	dst, err := net.Dial("tcp", p.target)
	if err != nil {
		_ = src.Close()
		return
	}
	goutil.Go(log.RootFields(), func(ctx context.Context) {
		defer src.Close()
		defer dst.Close()
		pipe(dst, src, &p.slow, p.marker)
	}, goutil.InheritCancel)
	defer src.Close()
	defer dst.Close()
	pipe(src, dst, nil, nil)
}

// pipe copies src to dst. delay, when non-nil, holds a chunk carrying marker
// while slow is set; clearing slow releases the hold so queued bytes flush
// promptly.
func pipe(dst, src net.Conn, delay *atomic.Bool, marker []byte) {
	buf := make([]byte, 32*1024)
	var tail []byte
	for {
		n, err := src.Read(buf)
		if n > 0 {
			chunk := buf[:n]
			if delay != nil {
				if len(marker) == 0 {
					hold(*delay)
				} else {
					window := make([]byte, 0, len(tail)+len(chunk))
					window = append(window, tail...)
					window = append(window, chunk...)
					if bytes.Contains(window, marker) {
						hold(*delay)
					}
					keep := len(marker) - 1
					if len(window) > keep {
						window = window[len(window)-keep:]
					}
					tail = window
				}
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

func hold(slow atomic.Bool) {
	if !slow.Load() {
		return
	}
	deadline := time.Now().Add(slowDelay)
	for time.Now().Before(deadline) {
		if !slow.Load() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
}
