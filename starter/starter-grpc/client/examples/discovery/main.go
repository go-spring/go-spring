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

// Package main is starter-grpc/client's discovery example: a self-contained
// smoke for the client-side load-balancing adapter (starter-grpc/client/balancer.go)
// built on go-spring.org/cloud/governance/dataplane/outbound/loadbalance. It
// starts three in-process Echo backends, adapts them through a static discovery
// backend, and drives one gRPC client that dials "gsdiscovery:///echo".
//
// It asserts the three acceptance behaviours end to end:
//
//  1. Even distribution — round-robin spreads requests evenly across instances.
//  2. Breaker eviction + recovery — a backend that starts failing is suspended
//     within a few requests (traffic stops reaching it), then readmitted after
//     it recovers and the cool-down elapses.
//  3. Kill an instance — removing a backend from discovery and stopping it makes
//     traffic drop it within seconds, with no request errors.
package main

import (
	"context"
	"fmt"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"go-spring.org/cloud/discovery"
	"go-spring.org/cloud/governance/dataplane/outbound"
	"go-spring.org/cloud/governance/dataplane/outbound/loadbalance"
	balancer "go-spring.org/cloud/loadbalance"
	"go-spring.org/cloud/smoke"
	"go-spring.org/spring/gs"
	StarterGRPCClient "go-spring.org/starter-grpc/client"
	"go-spring.org/starter-grpc/client/examples/basic/idl/proto"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
)

// ---------------------------------------------------------------------------
// Echo backend
// ---------------------------------------------------------------------------

type echoServer struct {
	proto.UnimplementedEchoServiceServer
	id   string
	fail atomic.Bool
}

func (s *echoServer) Echo(_ context.Context, _ *proto.EchoRequest) (*proto.EchoResponse, error) {
	if s.fail.Load() {
		return nil, status.Errorf(codes.Unavailable, "backend %s is failing", s.id)
	}
	// The response carries the backend id so the client can tally which
	// instance served each request.
	return &proto.EchoResponse{Message: s.id}, nil
}

type backend struct {
	id   string
	addr string
	h    *echoServer
	srv  *grpc.Server
}

func startBackend(id string) (*backend, error) {
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	h := &echoServer{id: id}
	srv := grpc.NewServer()
	proto.RegisterEchoServiceServer(srv, h)
	go func() { _ = srv.Serve(lis) }()
	return &backend{id: id, addr: lis.Addr().String(), h: h, srv: srv}, nil
}

// ---------------------------------------------------------------------------
// Dynamic in-memory discovery backend
// ---------------------------------------------------------------------------

type disco struct {
	mu  sync.Mutex
	eps []discovery.Endpoint
}

func newDisco(eps []discovery.Endpoint) *disco {
	return &disco{eps: eps}
}

func (d *disco) set(eps []discovery.Endpoint) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.eps = eps
}

func (d *disco) Resolve(_ context.Context, _ string) ([]discovery.Endpoint, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]discovery.Endpoint(nil), d.eps...), nil
}

// ---------------------------------------------------------------------------
// Test fixture
// ---------------------------------------------------------------------------

// world holds the three in-process backends and the mutable discovery directory
// the "default" backend bean wraps; it is registered as a bean so the test can
// mutate it while the container-owned client dials through it.
type world struct {
	backends map[string]*backend
	disco    *disco
}

// Service consumes the starter's dialer bean and the container runtime; the
// runtime supplies the load-balancing authority the short-fused eviction rule
// is pushed to.
type Service struct {
	Client  *StarterGRPCClient.Client `autowire:"grpc-client"`
	Runtime *outbound.Runtime         `autowire:""`
	World   *world                    `autowire:""`
}

// ---------------------------------------------------------------------------
// Client driver
// ---------------------------------------------------------------------------

// send fires n unary Echoes and tallies successful responses by backend id,
// returning the tally and the number of failed calls.
func send(ctx context.Context, client proto.EchoServiceClient, n int) (map[string]int, int) {
	hits := map[string]int{}
	errs := 0
	for range n {
		ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		resp, err := client.Echo(ctx, &proto.EchoRequest{Message: "hi"})
		cancel()
		if err != nil {
			errs++
			continue
		}
		hits[resp.Message]++
	}
	return hits, errs
}

// waitReady sends probe requests until responses have been seen from `want`
// distinct backends (all SubConns established) or the deadline passes.
func waitReady(ctx context.Context, client proto.EchoServiceClient, want int) {
	seen := map[string]bool{}
	smoke.Until(func() bool {
		ctx, cancel := context.WithTimeout(ctx, time.Second)
		resp, err := client.Echo(ctx, &proto.EchoRequest{Message: "warmup"})
		cancel()
		if err == nil {
			seen[resp.Message] = true
		}
		return len(seen) >= want
	}, 5*time.Second, fmt.Sprintf("%d backends reachable during warmup", want))
}

func main() {
	w := &world{backends: map[string]*backend{}}
	var eps []discovery.Endpoint
	for _, id := range []string{"A", "B", "C"} {
		b, err := startBackend(id)
		if err != nil {
			smoke.Fail("start backend %s: %v", id, err)
		}
		w.backends[id] = b
		eps = append(eps, discovery.Endpoint{Addr: b.addr, Healthy: true})
	}
	w.disco = newDisco(eps)

	gs.Provide(func() *world { return w })
	gs.Provide(func() discovery.Discovery { return w.disco }).Name("default")
	gs.Provide(&Service{}).As[gs.Rooter]()

	smoke.Run(runTest)
}

func runTest(ctx context.Context, ts *struct {
	Service *Service `autowire:""`
}) {
	s := ts.Service
	// A short-fused suspension policy so the breaker phases finish quickly: three
	// consecutive failures evict an instance, and a 2s cool-down readmits it. It
	// is a governance rule for the connection's label — the same shape a pushed
	// document has, which is what makes the policy hot-reloadable in production.
	// A selection must name its strategy: one that does not is replaced wholly
	// by the global base, knobs included. The ejection cap defaults to 10% of
	// the pool, which rounds down to zero endpoints here, so a three-endpoint
	// pool needs the cap lifted to evict one.
	if err := s.Runtime.LoadBalance.Apply(ctx, loadbalance.Settings{Rules: []loadbalance.Rule{{
		Service: StarterGRPCClient.GovernLabel("echo"),
		Selection: loadbalance.Selection{
			Balancer:           balancer.RoundRobin,
			RequestFailures:    3,
			SuspendDuration:    2 * time.Second,
			MaxEjectionPercent: 100,
		},
	}}}); err != nil {
		smoke.Fail("apply loadbalance settings: %v", err)
	}

	conn, err := s.Client.Dial("echo", "",
		grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		smoke.Fail("dial: %v", err)
	}
	defer conn.Close()
	client := proto.NewEchoServiceClient(conn)

	waitReady(ctx, client, 3)

	// -----------------------------------------------------------------
	// Phase 1: even round-robin distribution across three instances.
	// -----------------------------------------------------------------
	hits, errs := send(ctx, client, 30)
	if errs != 0 {
		smoke.Fail("phase 1: unexpected errors %d", errs)
	}
	for _, id := range []string{"A", "B", "C"} {
		if hits[id] < 8 || hits[id] > 12 {
			smoke.Fail("phase 1: uneven distribution: %v", hits)
		}
	}
	fmt.Printf("phase 1 OK: even distribution %v\n", hits)

	// -----------------------------------------------------------------
	// Phase 2: a backend that starts failing is evicted; then recovers.
	// -----------------------------------------------------------------
	s.World.backends["A"].h.fail.Store(true)

	// Warm-up burst: A returns errors until three consecutive failures suspend it.
	_, errs = send(ctx, client, 20)
	if errs == 0 {
		smoke.Fail("phase 2: expected some failures from A before eviction")
	}
	// Once evicted, a clean burst must not touch A at all — zero errors.
	hits, errs = send(ctx, client, 15)
	if errs != 0 || hits["A"] != 0 {
		smoke.Fail("phase 2: A not evicted (hits=%v errs=%d)", hits, errs)
	}
	fmt.Printf("phase 2a OK: failing A evicted, traffic on %v\n", hits)

	// Recover A and wait past the suspension cool-down; the half-open trial should
	// readmit it.
	s.World.backends["A"].h.fail.Store(false)
	time.Sleep(2500 * time.Millisecond)
	hits, errs = send(ctx, client, 30)
	if errs != 0 {
		smoke.Fail("phase 2b: unexpected errors after recovery: %d", errs)
	}
	if hits["A"] == 0 {
		smoke.Fail("phase 2b: recovered A not readmitted (hits=%v)", hits)
	}
	fmt.Printf("phase 2b OK: recovered A readmitted %v\n", hits)

	// -----------------------------------------------------------------
	// Phase 3: kill an instance — drop B from discovery and stop it.
	// -----------------------------------------------------------------
	s.World.disco.set([]discovery.Endpoint{
		{Addr: s.World.backends["A"].addr, Healthy: true},
		{Addr: s.World.backends["C"].addr, Healthy: true},
	})
	s.World.backends["B"].srv.Stop()
	time.Sleep(2 * time.Second) // let the resolver update and the SubConn drop

	hits, errs = send(ctx, client, 20)
	if errs != 0 {
		smoke.Fail("phase 3: unexpected errors after kill: %d", errs)
	}
	if hits["B"] != 0 {
		smoke.Fail("phase 3: killed B still receiving traffic (hits=%v)", hits)
	}
	if hits["A"] == 0 || hits["C"] == 0 {
		smoke.Fail("phase 3: surviving instances not both used (hits=%v)", hits)
	}
	fmt.Printf("phase 3 OK: killed B dropped, traffic on %v\n", hits)

	fmt.Println("all load-balancing smoke assertions passed")
}
