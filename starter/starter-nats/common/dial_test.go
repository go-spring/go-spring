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

package common

import (
	"bufio"
	"context"
	"io"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nats-io/nats.go"
)

// closedPort returns a "host:port" on which nothing listens, so Dial sees a
// refused connection.
func closedPort(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("reserve port: %v", err)
	}
	addr := ln.Addr().String()
	if err := ln.Close(); err != nil {
		t.Fatalf("release port: %v", err)
	}
	return addr
}

// fakeNATSServer is the minimal NATS wire peer the tests need: it sends INFO,
// answers PING, and records SUB and PUB frames. It does not route messages.
type fakeNATSServer struct {
	ln        net.Listener
	closeOnce sync.Once
	mu        sync.Mutex
	conns     []net.Conn
	subs      []string
	pubs      []string
}

func startFakeNATSServer(t *testing.T, addr string) *fakeNATSServer {
	t.Helper()
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		t.Fatalf("fake nats listen %s: %v", addr, err)
	}
	s := &fakeNATSServer{ln: ln}
	go s.accept()
	t.Cleanup(s.Close)
	return s
}

func (s *fakeNATSServer) accept() {
	for {
		conn, err := s.ln.Accept()
		if err != nil {
			return
		}
		s.mu.Lock()
		s.conns = append(s.conns, conn)
		s.mu.Unlock()
		go s.serve(conn)
	}
}

func (s *fakeNATSServer) serve(conn net.Conn) {
	defer conn.Close()
	_, port, _ := net.SplitHostPort(s.ln.Addr().String())
	info := `INFO {"server_id":"fake","server_name":"fake","version":"1.0.0","proto":1,"host":"127.0.0.1","port":` +
		port + `,"headers":true,"max_payload":1048576}` + "\r\n"
	if _, err := io.WriteString(conn, info); err != nil {
		return
	}
	r := bufio.NewReader(conn)
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")
		switch {
		case line == "PING":
			if _, err := io.WriteString(conn, "PONG\r\n"); err != nil {
				return
			}
		case strings.HasPrefix(line, "SUB "):
			fields := strings.Fields(line)
			switch len(fields) {
			case 3: // SUB <subject> <sid>
				s.recordSub(fields[1] + " ")
			case 4: // SUB <subject> <queue> <sid>
				s.recordSub(fields[1] + " " + fields[2])
			}
		case strings.HasPrefix(line, "PUB "):
			fields := strings.Fields(line)
			size, err := strconv.Atoi(fields[len(fields)-1])
			if err != nil {
				return
			}
			buf := make([]byte, size+2)
			if _, err := io.ReadFull(r, buf); err != nil {
				return
			}
			s.recordPub(string(buf[:size]))
		}
	}
}

func (s *fakeNATSServer) recordSub(key string) {
	s.mu.Lock()
	s.subs = append(s.subs, key)
	s.mu.Unlock()
}

func (s *fakeNATSServer) recordPub(payload string) {
	s.mu.Lock()
	s.pubs = append(s.pubs, payload)
	s.mu.Unlock()
}

func (s *fakeNATSServer) saw(sub, payload string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Contains(s.subs, sub) && slices.Contains(s.pubs, payload)
}

func (s *fakeNATSServer) Close() {
	s.closeOnce.Do(func() {
		_ = s.ln.Close()
		s.mu.Lock()
		for _, conn := range s.conns {
			_ = conn.Close()
		}
		s.conns = nil
		s.mu.Unlock()
	})
}

func waitUntil(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

// With RetryOnFailedConnect an unreachable server no longer fails Dial: the
// connection comes back in the reconnecting state, ping=false skips startup
// probing, and the health probe fails within its own budget. Turning ping=true
// turns that disconnected state into a boot failure bounded by ping-timeout,
// draining the connection.
func TestDialUnreachableLeavesReconnectingConnection(t *testing.T) {
	c := ConnConfig{
		URL:            "nats://" + closedPort(t),
		MaxReconnects:  -1,
		ReconnectWait:  20 * time.Millisecond,
		ConnectTimeout: 200 * time.Millisecond,
		PingTimeout:    100 * time.Millisecond,
	}
	nc, err := Dial(context.Background(), "test", c, nil)
	if err != nil {
		t.Fatalf("Dial: %v", err)
	}
	defer nc.Close()
	if !nc.IsReconnecting() {
		t.Fatalf("status = %v, want reconnecting", nc.Status())
	}

	if err := CheckStartupConnectivity(context.Background(), "test", nc, c); err != nil {
		t.Fatalf("ping=false startup check: %v", err)
	}

	pctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	if err := Ping(pctx, nc); err == nil {
		t.Fatal("Ping while reconnecting should fail")
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("Ping took %v, want bounded by its ctx", elapsed)
	}

	c.Ping = true
	start = time.Now()
	if err := CheckStartupConnectivity(context.Background(), "test", nc, c); err == nil {
		t.Fatal("ping=true startup check should fail while disconnected")
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("startup check took %v, want bounded by ping-timeout", elapsed)
	}
	if !nc.IsClosed() {
		t.Fatalf("status = %v, failed check should drain and close the connection", nc.Status())
	}
}

// While the connection is reconnecting, a subscription is registered and a
// publish is buffered; both are replayed once the server becomes reachable.
func TestReconnectingConnectionReplaysSubscriptionsAndBufferedPublishes(t *testing.T) {
	addr := closedPort(t)
	c := ConnConfig{
		URL:            "nats://" + addr,
		MaxReconnects:  -1,
		ReconnectWait:  20 * time.Millisecond,
		ConnectTimeout: 200 * time.Millisecond,
	}
	nc, err := Dial(context.Background(), "test", c, nil)
	if err != nil {
		t.Fatalf("Dial: %v", err)
	}
	defer nc.Close()
	if !nc.IsReconnecting() {
		t.Fatalf("status = %v, want reconnecting", nc.Status())
	}

	sub, err := nc.QueueSubscribe("t.subject", "q", func(*nats.Msg) {})
	if err != nil {
		t.Fatalf("QueueSubscribe while reconnecting: %v", err)
	}
	defer func() { _ = sub.Unsubscribe() }()
	if err := nc.Publish("t.subject", []byte("buffered")); err != nil {
		t.Fatalf("Publish while reconnecting: %v", err)
	}

	srv := startFakeNATSServer(t, addr)
	waitUntil(t, "reconnect", nc.IsConnected)
	waitUntil(t, "replayed subscription and buffered publish", func() bool {
		return srv.saw("t.subject q", "buffered")
	})
}

// Only local option/pool errors still fail construction; a failed dial is now
// asynchronous.
func TestDialStillFailsOnMalformedURL(t *testing.T) {
	c := ConnConfig{
		URL:            "nats://[::1",
		MaxReconnects:  60,
		ReconnectWait:  20 * time.Millisecond,
		ConnectTimeout: 200 * time.Millisecond,
	}
	if nc, err := Dial(context.Background(), "test", c, nil); err == nil {
		nc.Close()
		t.Fatal("Dial with a malformed URL should fail")
	}
}
