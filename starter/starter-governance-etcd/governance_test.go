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

package StarterGovernanceEtcd

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"go-spring.org/cloud/governance/capability/source"
	"go-spring.org/cloud/governance/dataplane/outbound/loadbalance"
	"go-spring.org/spring/gs"
	StarterEtcd "go-spring.org/starter-etcd"
	"go.etcd.io/etcd/api/v3/mvccpb"
	clientv3 "go.etcd.io/etcd/client/v3"
)

const govRulesV1 = `balancer: round_robin
`

const govRulesV2 = `balancer: least_conn
`

// fakeKV stands in for a live etcd: it serves one value and pipes synthetic
// watch events to the stream the source opened.
type fakeKV struct {
	val   string
	rev   int64
	watch chan clientv3.WatchResponse
}

func (f *fakeKV) Get(context.Context, string, ...clientv3.OpOption) (*clientv3.GetResponse, error) {
	return &clientv3.GetResponse{
		Kvs: []*mvccpb.KeyValue{{Value: []byte(f.val), ModRevision: f.rev}},
	}, nil
}

func (f *fakeKV) Watch(context.Context, string, ...clientv3.OpOption) clientv3.WatchChan {
	return f.watch
}

func (f *fakeKV) Close() error { return nil }

// put simulates an etcd PUT on the watched key.
func (f *fakeKV) put(val string) {
	f.rev++
	f.watch <- clientv3.WatchResponse{
		Events: []*clientv3.Event{{
			Type: clientv3.EventTypePut,
			Kv:   &mvccpb.KeyValue{Value: []byte(val), ModRevision: f.rev},
		}},
	}
}

func newGovTestSource(t *testing.T, val string) (*EtcdSource[loadbalance.Settings], *fakeKV) {
	t.Helper()
	fake := &fakeKV{val: val, rev: 1, watch: make(chan clientv3.WatchResponse, 8)}
	src, err := newEtcdSource[loadbalance.Settings](context.Background(), &etcdHub{cli: fake}, "/governance.yaml", false)
	if err != nil {
		t.Fatal(err)
	}
	return src, fake
}

// TestEtcdSource_PushChain covers the direct-watch chain: seed, PUT → parse →
// push, bad value keeps last good, byte-equal re-put is a no-op.
func TestEtcdSource_PushChain(t *testing.T) {
	src, fake := newGovTestSource(t, govRulesV1)
	if err := src.Init(); err != nil {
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

	// A PUT with new rules pushes.
	fake.put(govRulesV2)
	time.Sleep(100 * time.Millisecond) // the watch goroutine delivers async
	mu.Lock()
	got, n, ver := pushed.Balancer, pushes, pushedVersion
	mu.Unlock()
	if n != 1 || got != "least_conn" || ver != "2" {
		t.Fatalf("put should push new rules once: n=%d balancer=%v version=%q", n, got, ver)
	}

	// A bad value keeps the last good snapshot and pushes nothing.
	fake.put("govern: { broken")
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

	// A byte-equal re-put is a no-op.
	fake.put(govRulesV2)
	time.Sleep(100 * time.Millisecond)
	mu.Lock()
	n = pushes
	mu.Unlock()
	if n != 1 {
		t.Fatalf("byte-equal re-put must not push: n=%d", n)
	}
}

// TestEtcdSource_BadSeedFailsFast pins startup behavior: an unparseable
// initial value fails construction instead of arming a disabled center.
func TestEtcdSource_BadSeedFailsFast(t *testing.T) {
	fake := &fakeKV{val: "govern: {", watch: make(chan clientv3.WatchResponse, 1)}
	if _, err := newEtcdSource[loadbalance.Settings](context.Background(), &etcdHub{cli: fake}, "/governance.yaml", false); err == nil {
		t.Fatal("bad initial value should fail construction")
	}
}

// TestNewEtcdHubPingFailsFast pins the ping switch: with ping on, an
// unreachable cluster fails the hub constructor; with ping off the client stays
// lazy and construction succeeds.
func TestNewEtcdHubPingFailsFast(t *testing.T) {
	cp := &gs.ContextProvider{Context: context.Background()}
	c := transportConfig{Settings: StarterEtcd.Settings{
		Endpoints:   []string{"127.0.0.1:1"},
		DialTimeout: 100 * time.Millisecond,
		Ping:        true,
		PingTimeout: 200 * time.Millisecond,
	}}
	if _, err := newEtcdHub(cp, c); err == nil || !strings.Contains(err.Error(), "startup probe failed") {
		t.Fatalf("ping=true at an unreachable cluster should fail with startup probe error, got %v", err)
	}
	c.Ping = false
	hub, err := newEtcdHub(cp, c)
	if err != nil {
		t.Fatalf("ping=false must not probe: %v", err)
	}
	_ = hub.Close()
}
