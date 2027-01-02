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

package StarterConfigEtcd

import (
	"context"
	"sync"
	"testing"
	"time"

	"go-spring.org/cloud/actuator/refresh"
	StarterEtcd "go-spring.org/starter-etcd"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/flatten"
	"go-spring.org/stdlib/testing/assert"
	pb "go.etcd.io/etcd/api/v3/etcdserverpb"
	mvccpb "go.etcd.io/etcd/api/v3/mvccpb"
	clientv3 "go.etcd.io/etcd/client/v3"
)

func TestParseSource(t *testing.T) {
	// Full form: every query knob spelled out.
	cs, err := parseSource("127.0.0.1:2379/config/app.yaml?format=yaml&username=u&password=p&dialTimeout=2s", nil)
	assert.That(t, err).Nil()
	assert.That(t, cs.Endpoints).Equal([]string{"127.0.0.1:2379"})
	assert.That(t, cs.key).Equal("config/app.yaml")
	assert.That(t, cs.Username).Equal("u")
	assert.That(t, cs.Password).Equal("p")
	assert.That(t, cs.format).Equal("yaml")
	assert.That(t, cs.DialTimeout).Equal(2 * time.Second)

	// Defaults: format inferred from the key extension, 5s dial timeout.
	cs, err = parseSource("127.0.0.1:2379/config/app.json", nil)
	assert.That(t, err).Nil()
	assert.That(t, cs.format).Equal("json")
	assert.That(t, cs.DialTimeout).Equal(5 * time.Second)

	// No extension falls back to properties.
	cs, err = parseSource("127.0.0.1:2379/config/app", nil)
	assert.That(t, err).Nil()
	assert.That(t, cs.format).Equal("properties")

	// Missing server or key fails loudly.
	_, err = parseSource("onlykey", nil)
	assert.That(t, err).NotNil()
	_, err = parseSource("127.0.0.1:2379", nil)
	assert.That(t, err).NotNil()

	// An invalid dialTimeout is rejected instead of silently coerced.
	_, err = parseSource("127.0.0.1:2379/config/app?dialTimeout=not-a-duration", nil)
	assert.That(t, err).NotNil()
}

func TestParseSourceSettings(t *testing.T) {
	props := flatten.NewProperties(map[string]string{
		"spring.config.etcd.endpoints":                "10.0.0.1:2379,10.0.0.2:2379",
		"spring.config.etcd.username":                 "u-settings",
		"spring.config.etcd.password":                 "p-settings",
		"spring.config.etcd.dial-timeout":             "8s",
		"spring.config.etcd.tls.enabled":              "true",
		"spring.config.etcd.tls.cert-file":            "/certs/client.crt",
		"spring.config.etcd.tls.key-file":             "/certs/client.key",
		"spring.config.etcd.tls.ca-file":              "/certs/ca.crt",
		"spring.config.etcd.tls.server-name":          "etcd.internal",
		"spring.config.etcd.tls.insecure-skip-verify": "true",
	})
	cs, err := parseSource("config/app.yaml?username=u-override&dialTimeout=2s&format=yaml&retryMs=10", props)
	assert.That(t, err).Nil()
	assert.That(t, cs.Endpoints).Equal([]string{"10.0.0.1:2379", "10.0.0.2:2379"})
	assert.That(t, cs.Username).Equal("u-override")
	assert.That(t, cs.Password).Equal("p-settings")
	assert.That(t, cs.DialTimeout).Equal(2 * time.Second)
	assert.That(t, cs.TLS.Enabled).True()
	assert.That(t, cs.TLS.CertFile).Equal("/certs/client.crt")
	assert.That(t, cs.TLS.KeyFile).Equal("/certs/client.key")
	assert.That(t, cs.TLS.CAFile).Equal("/certs/ca.crt")
	assert.That(t, cs.TLS.ServerName).Equal("etcd.internal")
	assert.That(t, cs.TLS.InsecureSkipVerify).True()
	assert.That(t, cs.key).Equal("config/app.yaml")
	assert.That(t, cs.format).Equal("yaml")
	assert.That(t, cs.retryMs).Equal(10)

	// A partial settings block fails at bind time.
	partial := flatten.NewProperties(map[string]string{"spring.config.etcd.tls.enabled": "true"})
	_, err = parseSource("config/app.yaml", partial)
	assert.Error(t, err).Matches("bind etcd settings")

}

func TestClientKey(t *testing.T) {
	// The cache key separates clients only by credentials-bearing fields:
	// two sources differing in key or format share one client.
	cs := configSource{Settings: StarterEtcd.Settings{Endpoints: []string{"h:2379"}, Username: "u", Password: "p", DialTimeout: 5 * time.Second}, key: "a", format: "yaml"}
	same, _ := parseSource("h:2379/a?format=yaml&username=u&password=p", nil)
	assert.That(t, clientKey(cs)).Equal(clientKey(same))
	same.key, same.format = "b", "properties"
	assert.That(t, clientKey(cs)).Equal(clientKey(same))
	other, _ := parseSource("h:2379/a?username=u2", nil)
	assert.That(t, clientKey(cs)).NotEqual(clientKey(other))
}

func TestLifecycleRearmAndClose(t *testing.T) {
	c := newEtcdCtrl()
	ctx1 := c.watch.ctx

	// Close cancels the outgoing generation, mints the next one right away,
	// and empties the caches.
	c.Close()
	assert.That(t, ctx1.Err()).NotNil()
	assert.That(t, c.watch.ctx.Err()).Nil()
	assert.That(t, len(c.clients)).Equal(0)
	assert.That(t, len(c.watch.listened)).Equal(0)

	// Close twice is safe: the second cancel targets the live generation.
	c.Close()

	// A registration after Close runs on the minted generation. clientv3.New
	// is lazy and dials with retry backoff, so registering against an
	// unreachable endpoint spawns a watcher that harmlessly keeps retrying.
	cs := configSource{Settings: StarterEtcd.Settings{Endpoints: []string{"127.0.0.1:1"}, DialTimeout: time.Second}, key: "k"}
	cli, err := c.clientFor(context.Background(), cs)
	assert.That(t, err).Nil()
	c.watch.registerWatch(cli, cs, false, 0)
	assert.That(t, c.watch.ctx == ctx1).Equal(false)
	assert.That(t, c.watch.ctx.Err()).Nil()
	assert.That(t, len(c.watch.listened)).Equal(1)

	// A second registration on the live generation is deduplicated and keeps it.
	c.watch.registerWatch(cli, cs, false, 0)
	assert.That(t, len(c.watch.listened)).Equal(1)
	assert.That(t, c.watch.ctx.Err()).Nil()
}

func TestClientForCacheAndClose(t *testing.T) {
	// clientv3.New is lazy: it succeeds instantly against an unreachable
	// endpoint, so no live etcd is needed here.
	c := newEtcdCtrl()
	cs := configSource{Settings: StarterEtcd.Settings{Endpoints: []string{"127.0.0.1:1"}, DialTimeout: time.Second}, key: "k"}

	cli1, err := c.clientFor(context.Background(), cs)
	assert.That(t, err).Nil()
	cli2, err := c.clientFor(context.Background(), cs)
	assert.That(t, err).Nil()
	assert.That(t, cli2 == cli1).Equal(true)
	assert.That(t, len(c.clients)).Equal(1)

	// Close closes the cached client and drops the cache.
	c.Close()
	assert.That(t, len(c.clients)).Equal(0)

	// The next clientFor builds a fresh client.
	cli3, err := c.clientFor(context.Background(), cs)
	assert.That(t, err).Nil()
	assert.That(t, cli3 == cli1).Equal(false)
	c.Close()
}

func TestLoadRejectsBadSources(t *testing.T) {
	c := newEtcdCtrl()
	defer c.Close()

	// Malformed URL, missing host, missing key, bad dialTimeout: each fails
	// before any client is built, regardless of optional.
	for _, src := range []string{"%zz", "127.0.0.1:2379", "127.0.0.1:2379/k?dialTimeout=bogus"} {
		_, err := c.Load(context.Background(), false, src, nil)
		assert.That(t, err).NotNil()
		_, err = c.Load(context.Background(), true, src, nil)
		assert.That(t, err).NotNil()
	}
	assert.That(t, len(c.clients)).Equal(0)
}

func TestLoadGetFailure(t *testing.T) {
	c := newEtcdCtrl()
	defer c.Close()

	// Nothing listens on 127.0.0.1:1: the client is built lazily, but the Get
	// fails. Required and optional both error: a fetch failure is never
	// treated as an absent key.
	_, err := c.Load(context.Background(), false, "127.0.0.1:1/k?dialTimeout=100ms", nil)
	assert.That(t, err).NotNil()

	_, err = c.Load(context.Background(), true, "127.0.0.1:1/k2?dialTimeout=100ms", nil)
	assert.That(t, err).NotNil()
}

func TestLoadEmptyValueTreatedAsEmpty(t *testing.T) {
	// A key that exists with an empty value follows the same rule as a
	// missing key: optional skips it, required fails.
	fake := newFakeEtcd().get(kvResponse(3, ""), nil)
	c, err := newCtrlWithFake("127.0.0.1:2379/app.properties", fake)
	assert.That(t, err).Nil()
	defer c.Close()

	m, err := c.Load(context.Background(), true, "127.0.0.1:2379/app.properties", nil)
	assert.That(t, err).Nil()
	assert.That(t, m).Nil()

	_, err = c.Load(context.Background(), false, "127.0.0.1:2379/app.properties", nil)
	assert.That(t, err).NotNil()
}

func TestRegisterWatcherDedup(t *testing.T) {
	c := newEtcdCtrl()
	defer c.Close()

	cs, err := parseSource("127.0.0.1:1/k?dialTimeout=100ms", nil)
	assert.That(t, err).Nil()
	cli, err := c.clientFor(context.Background(), cs)
	assert.That(t, err).Nil()

	// Repeated Load calls install exactly one watcher per client+key.
	c.watch.registerWatch(cli, cs, false, 0)
	c.watch.registerWatch(cli, cs, false, 0)
	assert.That(t, len(c.watch.listened)).Equal(1)

	// A different key gets its own watcher entry.
	cs2 := cs
	cs2.key = "k2"
	c.watch.registerWatch(cli, cs2, true, 0)
	assert.That(t, len(c.watch.listened)).Equal(2)
}

// fakeEtcd fakes the etcd client surface (see etcdClient) so the load and watch
// success paths can be driven without a live server.
type fakeEtcd struct {
	mu      sync.Mutex
	gets    []fakeGet
	served  int
	watches int
	events  []clientv3.WatchResponse
	sent    int
}

type fakeGet struct {
	resp *clientv3.GetResponse
	err  error
}

func newFakeEtcd() *fakeEtcd { return &fakeEtcd{} }

// get scripts one Get result; scripted results are served in order and the
// last one repeats, standing in for a re-read.
func (f *fakeEtcd) get(resp *clientv3.GetResponse, err error) *fakeEtcd {
	f.gets = append(f.gets, fakeGet{resp, err})
	return f
}

// watch scripts the responses the next Watch subscription delivers.
func (f *fakeEtcd) watch(evs ...clientv3.WatchResponse) *fakeEtcd {
	f.events = append(f.events, evs...)
	return f
}

func (f *fakeEtcd) Get(context.Context, string, ...clientv3.OpOption) (*clientv3.GetResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.gets) == 0 {
		return nil, errutil.Explain(nil, "empty get script")
	}
	i := f.served
	if i >= len(f.gets) {
		i = len(f.gets) - 1
	} else {
		f.served++
	}
	return f.gets[i].resp, f.gets[i].err
}

func (f *fakeEtcd) Watch(ctx context.Context, _ string, _ ...clientv3.OpOption) clientv3.WatchChan {
	f.mu.Lock()
	f.watches++
	evs := f.events
	f.events = nil
	f.mu.Unlock()

	ch := make(chan clientv3.WatchResponse, len(evs)+1)
	for _, ev := range evs {
		ch <- ev
		f.mu.Lock()
		f.sent++
		f.mu.Unlock()
	}
	// Stay open like a healthy idle watch, and close when the watch generation
	// is cancelled so the loop exits instead of parking forever.
	go func() { <-ctx.Done(); close(ch) }()
	return ch
}

func (f *fakeEtcd) Close() error { return nil }

func (f *fakeEtcd) watchCalls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.watches
}

func (f *fakeEtcd) delivered() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.sent
}

// newCtrlWithFake pre-seeds the controller's client cache for source so
// clientFor returns the fake without any network.
func newCtrlWithFake(source string, fake etcdClient) (*etcdCtrl, error) {
	cs, err := parseSource(source, nil)
	if err != nil {
		return nil, err
	}
	c := newEtcdCtrl()
	c.clients[clientKey(cs)] = fake
	return c, nil
}

func kvResponse(rev int64, value string) *clientv3.GetResponse {
	return &clientv3.GetResponse{
		Header: &pb.ResponseHeader{Revision: rev},
		Kvs:    []*mvccpb.KeyValue{{Key: []byte("app"), Value: []byte(value), ModRevision: rev}},
	}
}

func TestLoadPropertiesFromClient(t *testing.T) {
	// The Get -> parse path, driven through the fake client (no live etcd).
	fake := newFakeEtcd().get(kvResponse(7, "greeting=hello\nnum=42\n"), nil)
	c, err := newCtrlWithFake("127.0.0.1:2379/app.properties", fake)
	assert.That(t, err).Nil()
	defer c.Close()

	m, err := c.Load(context.Background(), false, "127.0.0.1:2379/app.properties", nil)
	assert.That(t, err).Nil()
	assert.That(t, m["greeting"]).Equal("hello")
	assert.That(t, m["num"]).Equal("42")
}

func TestLoadOptionalSkipsOnEmptyKeyButNotGetFailure(t *testing.T) {
	// optional:true does not turn a fetch failure into a skip.
	fail := newFakeEtcd().get(nil, errutil.Explain(nil, "down"))
	c, err := newCtrlWithFake("127.0.0.1:2379/app.properties", fail)
	assert.That(t, err).Nil()
	defer c.Close()
	_, err = c.Load(context.Background(), true, "127.0.0.1:2379/app.properties", nil)
	assert.That(t, err).NotNil()

	// An empty key is skipped.
	empty := newFakeEtcd().get(&clientv3.GetResponse{Header: &pb.ResponseHeader{Revision: 3}}, nil)
	c2, err := newCtrlWithFake("127.0.0.1:2379/app.properties", empty)
	assert.That(t, err).Nil()
	defer c2.Close()
	m, err := c2.Load(context.Background(), true, "127.0.0.1:2379/app.properties", nil)
	assert.That(t, err).Nil()
	assert.That(t, len(m)).Equal(0)
}

func TestWatchLoopConsumesEvents(t *testing.T) {
	// A watch response carrying an event must reach the loop (that event is what
	// fires the refresh). The test observes the fake being drained, then Close
	// cancels the generation so the goroutine exits.
	fake := newFakeEtcd().
		get(kvResponse(7, "a=1\n"), nil).
		watch(clientv3.WatchResponse{
			Header: pb.ResponseHeader{Revision: 9},
			Events: []*clientv3.Event{{
				Type: clientv3.EventTypePut,
				Kv:   &mvccpb.KeyValue{Key: []byte("app"), Value: []byte("a=2\n"), ModRevision: 9},
			}},
		})
	c, err := newCtrlWithFake("127.0.0.1:2379/app.properties", fake)
	assert.That(t, err).Nil()
	_, err = c.Load(context.Background(), false, "127.0.0.1:2379/app.properties", nil)
	assert.That(t, err).Nil()
	defer c.Close()

	deadline := time.Now().Add(5 * time.Second)
	for fake.delivered() < 1 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	assert.That(t, fake.delivered()).Equal(1)
	assert.That(t, fake.watchCalls()).Equal(1)
}

// TestLoadRecordsRefreshReport pins the refresh-report wiring: Load records the
// source, the delivered version and a ready state.
func TestLoadRecordsRefreshReport(t *testing.T) {
	src := "127.0.0.1:2379/app.properties"
	fake := newFakeEtcd().get(kvResponse(7, "a=1\n"), nil)
	c, err := newCtrlWithFake(src, fake)
	assert.That(t, err).Nil()
	defer c.Close()

	m, err := c.Load(context.Background(), false, src, nil)
	assert.That(t, err).Nil()

	reps := c.Reports()
	assert.That(t, len(reps)).Equal(1)
	r := reps[0]
	assert.That(t, r.Item).Equal("config")
	assert.That(t, r.Source).Equal(src)
	assert.That(t, r.Version).Equal(refresh.MapVersion(m))
	assert.That(t, r.State).Equal(refresh.StateReady)

	// A malformed source is recorded as failed.
	_, err = c.Load(context.Background(), false, "%zz", nil)
	assert.That(t, err).NotNil()
	reps = c.Reports()
	assert.That(t, len(reps)).Equal(2)
	for _, rr := range reps {
		if rr.Source == "%zz" {
			assert.That(t, rr.State).Equal(refresh.StateFailed)
		}
	}
}
