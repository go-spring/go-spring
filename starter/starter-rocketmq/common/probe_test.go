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
	"context"
	"net"
	"strings"
	"testing"
	"time"
)

// TestProbeDisabled proves the startup probe is opt-in: with Ping false no dial
// is attempted, even for an unreachable address.
func TestProbeDisabled(t *testing.T) {
	c := ConnConfig{NameServers: []string{"127.0.0.1:1"}}
	if err := Probe(context.Background(), c); err != nil {
		t.Fatalf("ping disabled must not probe, got %v", err)
	}
}

// TestProbeReachable proves one reachable address satisfies the sweep and the
// probe returns nil.
func TestProbeReachable(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	c := ConnConfig{
		NameServers: []string{"127.0.0.1:1", ln.Addr().String()},
		Ping:        true,
		PingTimeout: time.Second,
	}
	if err := Probe(context.Background(), c); err != nil {
		t.Fatalf("probe with a reachable address must succeed, got %v", err)
	}
}

// TestProbeUnreachable proves a failed sweep carries the explained error the
// boot path returns, naming the configured server list.
func TestProbeUnreachable(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()

	c := ConnConfig{
		NameServers: []string{addr},
		Ping:        true,
		PingTimeout: 200 * time.Millisecond,
	}
	err = Probe(context.Background(), c)
	if err == nil {
		t.Fatal("probe against a closed port must fail")
	}
	if !strings.Contains(err.Error(), "rocketmq name server probe failed on") || !strings.Contains(err.Error(), addr) {
		t.Fatalf("unexpected probe error: %v", err)
	}
}

// TestPingReachable proves the runtime check reuses the same bounded TCP sweep
// and succeeds when one name server is reachable.
func TestPingReachable(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	c := ConnConfig{NameServers: []string{ln.Addr().String()}}
	if err := Ping(context.Background(), c); err != nil {
		t.Fatalf("runtime ping with a reachable address must succeed, got %v", err)
	}
}

// TestPingUnreachable proves the runtime check reports an unreachable name
// server with the explained error.
func TestPingUnreachable(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()

	c := ConnConfig{NameServers: []string{addr}}
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	err = Ping(ctx, c)
	if err == nil {
		t.Fatal("runtime ping against a closed port must fail")
	}
	if !strings.Contains(err.Error(), "rocketmq name server probe failed on") || !strings.Contains(err.Error(), addr) {
		t.Fatalf("unexpected ping error: %v", err)
	}
}
