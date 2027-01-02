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

// Package amqptest provides a minimal in-process AMQP 0-9-1 peer for wiring
// tests: it completes the connection handshake and answers the few channel
// methods a consumer/publisher test needs (Channel.Open/Close, Queue.Declare,
// Basic.Consume, Connection.Close) without a broker.
package amqptest

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"net"
	"sync"
	"sync/atomic"

	"go-spring.org/log"
	"go-spring.org/stdlib/goutil"
)

// Server is a minimal AMQP peer listening on an ephemeral loopback port. It
// also exposes the connection and consumer counters a reconnect test asserts on,
// and DropClients to simulate the broker dropping every open connection while
// the listener stays up.
type Server struct {
	ln net.Listener

	mu       sync.Mutex
	conns    map[net.Conn]struct{}
	accepted atomic.Int64
	consumes atomic.Int64
}

// Start starts a peer on 127.0.0.1:0.
func Start() (*Server, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	s := &Server{ln: ln, conns: make(map[net.Conn]struct{})}
	goutil.Go(log.RootFields(), func(ctx context.Context) { s.accept() }, goutil.InheritCancel)
	return s, nil
}

// Addr returns the listener's host:port.
func (s *Server) Addr() string { return s.ln.Addr().String() }

// URL returns an AMQP URL for the peer.
func (s *Server) URL() string { return "amqp://guest:guest@" + s.Addr() + "/" }

// DropClients closes every currently accepted client connection, simulating a
// broker-side connection loss; the listener keeps accepting reconnects.
func (s *Server) DropClients() {
	s.mu.Lock()
	conns := make([]net.Conn, 0, len(s.conns))
	for c := range s.conns {
		conns = append(conns, c)
	}
	s.mu.Unlock()
	for _, c := range conns {
		_ = c.Close()
	}
}

// Accepted reports how many connections the peer has accepted.
func (s *Server) Accepted() int64 { return s.accepted.Load() }

// Consumes reports how many Basic.Consume requests the peer has served.
func (s *Server) Consumes() int64 { return s.consumes.Load() }

// Close stops the listener and drops the connected clients.
func (s *Server) Close() error {
	err := s.ln.Close()
	s.DropClients()
	return err
}

func (s *Server) accept() {
	for {
		conn, err := s.ln.Accept()
		if err != nil {
			return
		}
		s.accepted.Add(1)
		s.mu.Lock()
		s.conns[conn] = struct{}{}
		s.mu.Unlock()
		goutil.Go(log.RootFields(), func(ctx context.Context) {
			defer func() {
				s.mu.Lock()
				delete(s.conns, conn)
				s.mu.Unlock()
			}()
			s.handle(conn)
		}, goutil.InheritCancel)
	}
}

func (s *Server) handle(conn net.Conn) {
	defer conn.Close()

	// Protocol header: "AMQP\x00\x00\x09\x01".
	hdr := make([]byte, 8)
	if _, err := io.ReadFull(conn, hdr); err != nil {
		return
	}

	// Connection.Start.
	if err := writeMethod(conn, 0, 10, 10, startArgs()); err != nil {
		return
	}
	// Connection.StartOk.
	if _, _, _, err := readFrame(conn); err != nil {
		return
	}
	// Connection.Tune.
	if err := writeMethod(conn, 0, 10, 30, tuneArgs()); err != nil {
		return
	}
	// Connection.TuneOk then Connection.Open; answer OpenOk.
	for {
		typ, _, payload, err := readFrame(conn)
		if err != nil {
			return
		}
		if typ != 1 || len(payload) < 4 {
			continue
		}
		class := binary.BigEndian.Uint16(payload[0:2])
		method := binary.BigEndian.Uint16(payload[2:4])
		if class == 10 && method == 40 {
			if err := writeMethod(conn, 0, 10, 41, shortstr("")); err != nil {
				return
			}
			break
		}
	}

	for {
		typ, ch, payload, err := readFrame(conn)
		if err != nil {
			return
		}
		if typ != 1 || len(payload) < 4 {
			continue
		}
		class := binary.BigEndian.Uint16(payload[0:2])
		method := binary.BigEndian.Uint16(payload[2:4])
		args := payload[4:]
		switch {
		case class == 10 && method == 50: // Connection.Close
			_ = writeMethod(conn, 0, 10, 51, nil)
			return
		case class == 20 && method == 10: // Channel.Open
			_ = writeMethod(conn, ch, 20, 11, []byte{0, 0, 0, 0})
		case class == 20 && method == 40: // Channel.Close
			_ = writeMethod(conn, ch, 20, 41, nil)
		case class == 50 && method == 10: // Queue.Declare
			queue := ""
			if len(args) >= 2 {
				queue = readShortstr(args[2:])
			}
			var b bytes.Buffer
			b.Write(shortstr(queue))
			b.Write([]byte{0, 0, 0, 0, 0, 0, 0, 0}) // message count + consumer count
			_ = writeMethod(conn, ch, 50, 11, b.Bytes())
		case class == 60 && method == 20: // Basic.Consume
			s.consumes.Add(1)
			_ = writeMethod(conn, ch, 60, 21, shortstr("ctag"))
		}
	}
}

func readFrame(r io.Reader) (byte, uint16, []byte, error) {
	var hdr [7]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return 0, 0, nil, err
	}
	typ := hdr[0]
	ch := binary.BigEndian.Uint16(hdr[1:3])
	size := binary.BigEndian.Uint32(hdr[3:7])
	payload := make([]byte, size)
	if _, err := io.ReadFull(r, payload); err != nil {
		return 0, 0, nil, err
	}
	var end [1]byte
	if _, err := io.ReadFull(r, end[:]); err != nil {
		return 0, 0, nil, err
	}
	return typ, ch, payload, nil
}

func writeMethod(w io.Writer, ch, class, method uint16, args []byte) error {
	payload := make([]byte, 4, 4+len(args))
	binary.BigEndian.PutUint16(payload[0:2], class)
	binary.BigEndian.PutUint16(payload[2:4], method)
	payload = append(payload, args...)
	hdr := make([]byte, 7)
	hdr[0] = 1 // method frame
	binary.BigEndian.PutUint16(hdr[1:3], ch)
	binary.BigEndian.PutUint32(hdr[3:7], uint32(len(payload)))
	if _, err := w.Write(hdr); err != nil {
		return err
	}
	if _, err := w.Write(payload); err != nil {
		return err
	}
	_, err := w.Write([]byte{0xCE})
	return err
}

func startArgs() []byte {
	var b bytes.Buffer
	b.Write([]byte{0, 9})       // version major/minor
	b.Write([]byte{0, 0, 0, 0}) // server-properties: empty table
	b.Write(longstr("PLAIN"))
	b.Write(longstr("en_US"))
	return b.Bytes()
}

func tuneArgs() []byte {
	var b bytes.Buffer
	_ = binary.Write(&b, binary.BigEndian, uint16(2047))
	_ = binary.Write(&b, binary.BigEndian, uint32(131072))
	_ = binary.Write(&b, binary.BigEndian, uint16(0))
	return b.Bytes()
}

func shortstr(s string) []byte {
	return append([]byte{byte(len(s))}, s...)
}

func longstr(s string) []byte {
	b := make([]byte, 4, 4+len(s))
	binary.BigEndian.PutUint32(b, uint32(len(s)))
	return append(b, s...)
}

func readShortstr(b []byte) string {
	if len(b) == 0 {
		return ""
	}
	n := int(b[0])
	if len(b) < 1+n {
		return ""
	}
	return string(b[1 : 1+n])
}
