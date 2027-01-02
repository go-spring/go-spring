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

package StarterGovernanceNacos

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/nacos-group/nacos-sdk-go/v2/clients/config_client"
	"github.com/nacos-group/nacos-sdk-go/v2/vo"
	"go-spring.org/cloud/governance/capability/source"
	"go-spring.org/cloud/governance/dataplane/outbound/loadbalance"
)

const govRulesV1 = `balancer: round_robin
`

const govRulesV2 = `balancer: least_conn
`

// fakeConfigClient stands in for a nacos server: it serves one document and
// records the installed listener so tests can play publishes. Unimplemented
// methods come from the embedded interface (nil panics if wrongly touched).
type fakeConfigClient struct {
	config_client.IConfigClient

	mu       sync.Mutex
	data     string
	getErr   error
	listens  int
	closed   bool
	onChange func(namespace, group, dataId, data string)
}

func (f *fakeConfigClient) GetConfig(context.Context, vo.ConfigParam) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.getErr != nil {
		return "", f.getErr
	}
	return f.data, nil
}

func (f *fakeConfigClient) ListenConfig(_ context.Context, p vo.ConfigParam) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.listens++
	f.onChange = p.OnChange
	return nil
}

func (f *fakeConfigClient) CancelListenConfig(context.Context, vo.ConfigParam) error { return nil }

func (f *fakeConfigClient) Close() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closed = true
	return nil
}

// publish simulates a nacos config push.
func (f *fakeConfigClient) publish(data string) {
	f.mu.Lock()
	f.data = data
	cb := f.onChange
	f.mu.Unlock()
	if cb != nil {
		cb("", "DEFAULT_GROUP", "governance.yaml", data)
	}
}

func newGovTestSource(t *testing.T, data string) (*NacosSource[loadbalance.Settings], *fakeConfigClient) {
	t.Helper()
	fake := &fakeConfigClient{data: data}
	src, err := newNacosSource[loadbalance.Settings](context.Background(), &nacosHub{cli: fake, group: "DEFAULT_GROUP"}, "governance.yaml", false)
	if err != nil {
		t.Fatal(err)
	}
	return src, fake
}

// TestNacosSource_PushChain covers the direct-listener chain: seed, publish →
// parse → push, bad publish keeps last good, byte-equal re-push is a no-op.
func TestNacosSource_PushChain(t *testing.T) {
	src, fake := newGovTestSource(t, govRulesV1)
	if err := src.Run(context.Background()); err != nil {
		t.Fatal(err)
	}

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

	if snap := src.Snapshot(); snap.Value.Balancer != "round_robin" || snap.Version != source.ContentVersion([]byte(govRulesV1)) {
		t.Fatalf("seed snapshot: %+v", snap)
	}

	// A publish with new rules pushes.
	fake.publish(govRulesV2)
	mu.Lock()
	got, n, ver := pushed.Balancer, pushes, pushedVersion
	mu.Unlock()
	if n != 1 || got != "least_conn" || ver != source.ContentVersion([]byte(govRulesV2)) {
		t.Fatalf("publish should push new rules once: n=%d balancer=%v version=%q", n, got, ver)
	}

	// A bad publish keeps the last good snapshot and pushes nothing.
	fake.publish("govern: { broken")
	if cfg := src.Snapshot().Value; cfg.Balancer != "least_conn" {
		t.Fatalf("bad publish must keep last good snapshot: %+v", cfg)
	}
	mu.Lock()
	n = pushes
	mu.Unlock()
	if n != 1 {
		t.Fatalf("bad publish must not push: n=%d", n)
	}

	// A byte-equal re-push (nacos may re-deliver on reconnect) is a no-op.
	fake.publish(govRulesV2)
	mu.Lock()
	n = pushes
	mu.Unlock()
	if n != 1 {
		t.Fatalf("byte-equal re-push must not push: n=%d", n)
	}
}

// TestNacosSource_BadSeedFailsFast pins startup behavior: an unparseable
// initial document fails construction instead of arming a disabled center.
func TestNacosSource_BadSeedFailsFast(t *testing.T) {
	fake := &fakeConfigClient{data: "govern: {"}
	if _, err := newNacosSource[loadbalance.Settings](context.Background(), &nacosHub{cli: fake, group: "DEFAULT_GROUP"}, "governance.yaml", false); err == nil {
		t.Fatal("bad initial document should fail construction")
	}
}

// TestNacosSource_AbsentOptionalStaysUnconfigured pins the derived-dataId
// contract: an absent document (nacos reports it as empty content, no error)
// leaves the root unconfigured instead of failing startup.
func TestNacosSource_AbsentOptionalStaysUnconfigured(t *testing.T) {
	fake := &fakeConfigClient{data: ""}
	src, err := newNacosSource[loadbalance.Settings](context.Background(),
		&nacosHub{cli: fake, group: "DEFAULT_GROUP"}, "derived-governance.yaml", true)
	if err != nil {
		t.Fatalf("absent derived document must not fail startup: %v", err)
	}
	if got := src.Snapshot(); got.Value.Balancer != "" || got.Version != "" {
		t.Fatalf("absent document should seed the empty snapshot, got %+v", got)
	}
}

// TestNacosSource_ReadErrorFailsEvenWhenOptional pins the distinction the SDK
// makes: a GetConfig error is a real failure (unreachable server, bad params),
// not an absent document, so optional must not swallow it.
func TestNacosSource_ReadErrorFailsEvenWhenOptional(t *testing.T) {
	fake := &fakeConfigClient{getErr: errors.New("nacos unreachable")}
	if _, err := newNacosSource[loadbalance.Settings](context.Background(),
		&nacosHub{cli: fake, group: "DEFAULT_GROUP"}, "derived-governance.yaml", true); err == nil {
		t.Fatal("a read error at an optional derived dataId must fail startup")
	}
}

// TestNacosSource_CloseCancelsListenerOnly pins the destroy path: the source
// removes its listener, while the shared client is the hub's to close.
func TestNacosSource_CloseCancelsListenerOnly(t *testing.T) {
	fake := &fakeConfigClient{data: govRulesV1}
	hub := &nacosHub{cli: fake, group: "DEFAULT_GROUP"}
	src, err := newNacosSource[loadbalance.Settings](context.Background(), hub, "governance.yaml", false)
	if err != nil {
		t.Fatal(err)
	}
	if err := src.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := src.Close(); err != nil {
		t.Fatal(err)
	}
	if fake.closed {
		t.Fatal("the source must not close the shared client")
	}
	if err := hub.Close(); err != nil {
		t.Fatal(err)
	}
	if !fake.closed {
		t.Fatal("the hub must close the shared client")
	}
}
