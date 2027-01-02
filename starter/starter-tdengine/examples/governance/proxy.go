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
	"encoding/binary"
	"net"
	"sync/atomic"
	"time"

	"go-spring.org/log"
	"go-spring.org/stdlib/goutil"
)

const slowDelay = 600 * time.Millisecond

// slowProxy forwards TCP to taosAdapter and can delay a matching client frame
// on demand. TDengine SQL has no sleep function, so the proxy supplies the slow
// operation the timeout rule needs; the smoke toggles slow while calls run.
//
// Only chunks carrying marker are delayed: the websocket handshake and connect
// action stay fast, so a new connection can bootstrap before its query is held.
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
			if delay != nil && len(marker) > 0 {
				window := make([]byte, 0, len(tail)+len(chunk))
				window = append(window, tail...)
				window = append(window, chunk...)
				// Client->server WebSocket frames are masked, so the SQL text is
				// only readable after unmasking the frame payload.
				if bytes.Contains(window, marker) || wsPayloadContains(chunk, marker) {
					hold(*delay)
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

// wsPayloadContains reports whether a client->server WebSocket frame in chunk
// carries marker in its unmasked payload.
func wsPayloadContains(chunk, marker []byte) bool {
	for off := 0; off+2 <= len(chunk); {
		b0, b1 := chunk[off], chunk[off+1]
		if b0&0x70 != 0 {
			return false
		}
		masked := b1&0x80 != 0
		length := int(b1 & 0x7f)
		p := off + 2
		if length == 126 {
			if p+2 > len(chunk) {
				return false
			}
			length = int(binary.BigEndian.Uint16(chunk[p : p+2]))
			p += 2
		} else if length == 127 {
			if p+8 > len(chunk) {
				return false
			}
			length = int(binary.BigEndian.Uint64(chunk[p : p+8]))
			p += 8
		}
		end := p + length
		if end > len(chunk) {
			end = len(chunk)
		}
		payload := chunk[p:end]
		if masked {
			if p+4 > len(chunk) {
				return false
			}
			mask := chunk[p : p+4]
			p += 4
			if p+length > len(chunk) {
				return false
			}
			payload = make([]byte, length)
			for i := range payload {
				payload[i] = chunk[p+i] ^ mask[i%4]
			}
		}
		if bytes.Contains(payload, marker) {
			return true
		}
		if p+length > len(chunk) {
			return false
		}
		off = p + length
	}
	return false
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
