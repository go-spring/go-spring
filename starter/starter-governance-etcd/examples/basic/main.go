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

// Command example demonstrates the etcd governance rule source: the selection
// rules live in their OWN etcd key (not in app.properties and not in a config
// import), watched by starter-governance-etcd. The example seeds round-robin
// before startup, then publishes least-conn on the same key and observes the
// selection flip — no restart, and no app-wide property re-bind. It then
// publishes consistent_hash and binds a caller affinity key with
// chain.WithOptions to show the routing input the strategy reads.
package main

import (
	"context"
	"fmt"
	"time"

	"go-spring.org/cloud/discovery"
	"go-spring.org/cloud/governance/dataplane/outbound"
	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	govlb "go-spring.org/cloud/governance/dataplane/outbound/loadbalance"
	"go-spring.org/cloud/loadbalance"
	"go-spring.org/cloud/smoke"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	StarterEtcd "go-spring.org/starter-etcd"
	_ "go-spring.org/starter-governance-etcd"
)

const (
	etcdKey  = "/gs-govern-demo/governance/loadbalance.yaml"
	etcdAddr = "127.0.0.1:2379"
)

const rulesV1 = `balancer: round_robin
`

const rulesV2 = `balancer: least_conn
`

const rulesV3 = `balancer: consistent_hash
consistent-hash-replicas: 200
`

// demo reads the resolved policy off the field-injected runtime, so
// a rule push is visible without any client wiring.
type demo struct {
	Center *outbound.Runtime `autowire:""`
}

func main() {
	gs.Provide(&demo{}).As[gs.Rooter]()

	// Seed the key BEFORE the container starts: the source's construction does
	// an initial Get, so a missing key would fail startup by design.
	if err := publish(log.RootFields(), rulesV1); err != nil {
		smoke.Fail("seed rules failed: key=%v, err=%v", etcdKey, err)
	}

	smoke.Run(runTest)
}

// selectionChain builds the demo service's selection chain once. The manager
// owns one chain per service, so the chain is created at startup and polled for
// the selection a pushed document resolves to.
func selectionChain(center *outbound.Runtime) (*govlb.Chain, error) {
	return center.LoadBalance.Chain(
		func(context.Context) ([]discovery.Endpoint, error) {
			return []discovery.Endpoint{
				{Addr: "10.0.0.1:8080", Healthy: true, Weight: 1},
				{Addr: "10.0.0.2:8080", Healthy: true, Weight: 1},
				{Addr: "10.0.0.3:8080", Healthy: true, Weight: 1},
			}, nil
		}, "demo:service")
}

// runTest self-asserts the push chain: the cold-loaded round-robin selection,
// then least-conn after publishing v2, then consistent_hash keyed by the
// caller's chain.WithOptions. The selection has no OnChanged hook, so the test
// polls the chain it built.
func runTest(ctx context.Context, ts *struct {
	Center *outbound.Runtime `autowire:""`
}) {
	ch, err := selectionChain(ts.Center)
	if err != nil {
		smoke.Fail("build selection chain failed: %v", err)
	}

	// Cold load: the seeded document is already in effect.
	got := ch.Selection().Balancer
	if got != loadbalance.RoundRobin {
		smoke.Fail("cold-load mismatch: balancer=%q, want %q", got, loadbalance.RoundRobin)
	}
	fmt.Println("cold-load OK: balancer is", got)

	// Hot push: publish v2, then poll until the center applies it.
	if err := publish(ctx, rulesV2); err != nil {
		smoke.Fail("publish rules failed: %v", err)
	}
	smoke.Until(func() bool {
		return ch.Selection().Balancer == loadbalance.LeastConn
	}, 15*time.Second, "rule push to least_conn")
	got = ch.Selection().Balancer
	fmt.Println("rule push observed: balancer is now", got)

	// Caller-stated affinity: consistent_hash reads HashKey from the context the
	// application binds via chain.WithOptions; no starter derives it. Without
	// the option the same strategy falls back to round-robin.
	if err := publish(ctx, rulesV3); err != nil {
		smoke.Fail("publish consistent_hash rules failed: %v", err)
	}
	smoke.Until(func() bool {
		return ch.Selection().Balancer == loadbalance.ConsistentHash
	}, 15*time.Second, "rule push to consistent_hash")
	fmt.Println("rule push observed: balancer is now", ch.Selection().Balancer)

	exec := govlb.Wrap(ch, nil)
	round := func(ctx context.Context) string {
		rec := new(chain.Recorder)
		rec.NewRound()
		var addr string
		err := exec.Execute(ctx, chain.Operation{}, rec, func(_ context.Context, rd *chain.Round) error {
			addr = rd.Peer.Addr
			return nil
		})
		if err != nil {
			smoke.Fail("round failed: %v", err)
		}
		return addr
	}
	keyed := func(key string) context.Context {
		return chain.WithOptions(ctx, chain.Options{HashKey: key})
	}

	first := round(keyed("user-42"))
	for i := range 5 {
		if addr := round(keyed("user-42")); addr != first {
			smoke.Fail("hash key affinity broken: round %d picked %q, want %q", i, addr, first)
		}
	}
	seen := map[string]bool{}
	for _, key := range []string{"alice", "bob", "carol", "dave", "erin", "frank", "grace", "heidi"} {
		seen[round(keyed(key))] = true
	}
	if len(seen) < 2 {
		smoke.Fail("consistent_hash spread check: every key landed on %q", first)
	}
	round(ctx) // unkeyed: falls back to round-robin and still answers
	fmt.Println("consistent_hash OK: keyed rounds stayed affine, unkeyed fallback answered")
}

// publish writes the rules document to the watched etcd key.
func publish(ctx context.Context, doc string) error {
	cli, err := StarterEtcd.New(StarterEtcd.Settings{
		Endpoints:   []string{etcdAddr},
		DialTimeout: 5 * time.Second,
	})
	if err != nil {
		return err
	}
	defer func() { _ = cli.Close() }()
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	_, err = cli.Put(ctx, etcdKey, doc, 0)
	return err
}
