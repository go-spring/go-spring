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

package StarterGovernanceConsul

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/hashicorp/consul/api"
	"go-spring.org/cloud/governance/capability/source"
	"go-spring.org/cloud/governance/dataplane/outbound/loadbalance"
)

const govRulesV1 = `balancer: round_robin
`

const govRulesV2 = `balancer: least_conn
`

type fakeConsul struct {
	mu      sync.Mutex
	pair    *api.KVPair
	seeded  bool
	updates chan *api.KVPair
}

func (f *fakeConsul) Get(ctx context.Context, _ string, _ *api.QueryOptions) (*api.KVPair, *api.QueryMeta, error) {
	f.mu.Lock()
	if !f.seeded {
		f.seeded = true
		p := f.pair
		var m *api.QueryMeta
		if p != nil {
			m = &api.QueryMeta{LastIndex: p.ModifyIndex}
		}
		f.mu.Unlock()
		if p == nil {
			return nil, &api.QueryMeta{}, nil
		}
		return p, m, nil
	}
	f.mu.Unlock()
	select {
	case p := <-f.updates:
		f.mu.Lock()
		f.pair = p
		f.mu.Unlock()
		return p, &api.QueryMeta{LastIndex: p.ModifyIndex}, nil
	case <-ctx.Done():
		return nil, nil, ctx.Err()
	}
}

func (f *fakeConsul) Probe(context.Context) error { return nil }

func (f *fakeConsul) put(val string) {
	f.mu.Lock()
	var idx uint64
	if f.pair != nil {
		idx = f.pair.ModifyIndex
	}
	idx++
	p := &api.KVPair{Key: "k", Value: []byte(val), ModifyIndex: idx}
	f.pair = p
	f.mu.Unlock()
	f.updates <- p
}

func newGovTestSource(t *testing.T, val string) (*ConsulSource[loadbalance.Settings], *fakeConsul) {
	t.Helper()
	fake := &fakeConsul{
		pair:    &api.KVPair{Key: "k", Value: []byte(val), ModifyIndex: 1},
		updates: make(chan *api.KVPair, 8),
	}
	src, err := newConsulSource[loadbalance.Settings](context.Background(),
		&consulHub{cli: fake}, "k", false)
	if err != nil {
		t.Fatal(err)
	}
	return src, fake
}

func TestConsulSource_PushChain(t *testing.T) {
	src, fake := newGovTestSource(t, govRulesV1)
	if err := src.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = src.Close() }()

	var mu sync.Mutex
	var pushes int
	var pushed loadbalance.Settings
	var pushedVersion string
	src.Subscribe(func(_ context.Context, sn source.Snapshot[loadbalance.Settings]) {
		mu.Lock()
		pushed = sn.Value
		pushedVersion = sn.Version
		pushes++
		mu.Unlock()
	})

	if snap := src.Snapshot(); snap.Value.Balancer != "round_robin" || snap.Version != "1" {
		t.Fatalf("seed snapshot: %+v", snap)
	}

	fake.put(govRulesV2)
	time.Sleep(100 * time.Millisecond)
	mu.Lock()
	got, n, ver := pushed.Balancer, pushes, pushedVersion
	mu.Unlock()
	if n != 1 || got != "least_conn" || ver != "2" {
		t.Fatalf("put should push new rules once: n=%d balancer=%v version=%q", n, got, ver)
	}

	fake.put("consistent-hash-replicas: nope")
	time.Sleep(100 * time.Millisecond)
	if cfg := src.Snapshot().Value; cfg.Balancer != "least_conn" {
		t.Fatalf("bad put must keep last good snapshot: %+v", cfg)
	}
	mu.Lock()
	n = pushes
	mu.Unlock()
	if n != 1 {
		t.Fatalf("bad put must not push: n=%d", n)
	}

	fake.put(govRulesV2)
	time.Sleep(100 * time.Millisecond)
	mu.Lock()
	n = pushes
	mu.Unlock()
	if n != 1 {
		t.Fatalf("byte-equal re-put must not push: n=%d", n)
	}
}

func TestConsulSource_BadSeedFailsFast(t *testing.T) {
	fake := &fakeConsul{
		pair:    &api.KVPair{Key: "k", Value: []byte("consistent-hash-replicas: nope"), ModifyIndex: 1},
		updates: make(chan *api.KVPair, 1),
	}
	if _, err := newConsulSource[loadbalance.Settings](context.Background(),
		&consulHub{cli: fake}, "k", false); err == nil {
		t.Fatal("bad seed must fail construction")
	}
}

func TestConsulSource_OptionalMissing(t *testing.T) {
	fake := &fakeConsul{updates: make(chan *api.KVPair, 1)}
	src, err := newConsulSource[loadbalance.Settings](context.Background(),
		&consulHub{cli: fake}, "k", true)
	if err != nil {
		t.Fatal(err)
	}
	if snap := src.Snapshot(); snap.Value.Balancer != "" {
		t.Fatalf("optional missing must seed the zero document: %+v", snap)
	}
}
