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

package StarterConfigNacos

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nacos-group/nacos-sdk-go/v2/vo"
	"go-spring.org/cloud/actuator/refresh"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/flatten"
	"go-spring.org/stdlib/netutil"
	"go-spring.org/stdlib/testing/assert"
)

// fakeConfigClient stands in for a nacos server: it serves one document and
// records the installed listener. It implements exactly the nacosClient
// surface the starter consumes. getErr/listenErr inject failures for error-path
// tests; listens counts ListenConfig calls so listener-dedup can be asserted;
// closes counts CloseClient calls for lifecycle tests.
type fakeConfigClient struct {
	mu        sync.Mutex
	data      string
	getErr    error
	listenErr error
	listens   int
	closes    int
	onChange  func(namespace, group, dataId, data string)
}

func (f *fakeConfigClient) GetConfig(context.Context, vo.ConfigParam) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.data, f.getErr
}

func (f *fakeConfigClient) ListenConfig(_ context.Context, p vo.ConfigParam) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.listenErr != nil {
		return f.listenErr
	}
	f.listens++
	f.onChange = p.OnChange
	return nil
}

func (f *fakeConfigClient) CancelListenConfig(vo.ConfigParam) error { return nil }

// listensCount reads the counter under the lock: an install-retry goroutine may
// still be running when a test checks it.
func (f *fakeConfigClient) listensCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.listens
}

func (f *fakeConfigClient) Close() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closes++
	return nil
}

func TestParseSource(t *testing.T) {
	// Full form: every query knob spelled out.
	cs, err := parseSource("127.0.0.1:8848/app.yaml?group=G&namespace=ns&username=u&password=p&timeoutMs=1000&format=yaml", nil)
	assert.That(t, err).Nil()
	assert.That(t, cs.Servers).Equal([]string{"127.0.0.1:8848"})
	assert.That(t, cs.dataID).Equal("app.yaml")
	assert.That(t, cs.group).Equal("G")
	assert.That(t, cs.Namespace).Equal("ns")
	assert.That(t, cs.Username).Equal("u")
	assert.That(t, cs.Password).Equal("p")
	assert.That(t, cs.Timeout).Equal(time.Second)
	assert.That(t, cs.format).Equal("yaml")

	// Defaults: DEFAULT_GROUP, format inferred from the data-id extension.
	cs, err = parseSource("127.0.0.1:8848/app.properties", nil)
	assert.That(t, err).Nil()
	assert.That(t, cs.group).Equal("DEFAULT_GROUP")
	assert.That(t, cs.format).Equal("properties")
	assert.That(t, cs.Timeout).Equal(5 * time.Second)

	// No extension falls back to properties.
	cs, err = parseSource("127.0.0.1:8848/app", nil)
	assert.That(t, err).Nil()
	assert.That(t, cs.format).Equal("properties")

	// Missing server or data id fails loudly.
	_, err = parseSource("onlydata", nil)
	assert.That(t, err).NotNil()
	_, err = parseSource("127.0.0.1:8848", nil)
	assert.That(t, err).NotNil()
	// Bad timeoutMs is rejected at parse time — including zero, which the
	// SDK would otherwise read as "no timeout" and stall the refresh cycle.
	_, err = parseSource("127.0.0.1:8848/app?timeoutMs=abc", nil)
	assert.That(t, err).NotNil()
	_, err = parseSource("127.0.0.1:8848/app?timeoutMs=0", nil)
	assert.That(t, err).NotNil()

	// An explicit path-only source has no host: the address check fires.
	_, err = parseSource("/app.properties", nil)
	assert.That(t, err).NotNil()

	// A missing port survives parsing (host-only) — it is rejected later,
	// when the client is built.
	cs, err = parseSource("nohost/app.properties", nil)
	assert.That(t, err).Nil()
	assert.That(t, cs.Servers).Equal([]string{"nohost"})

	// The host part also takes a comma-separated cluster list — the same
	// shorthand the `server` property key accepts. Padding and blanks are
	// dropped.
	cs, err = parseSource("10.0.0.1:8848, 10.0.0.2:8848,,10.0.0.3:8848/app.properties", nil)
	assert.That(t, err).Nil()
	assert.That(t, cs.Servers).Equal([]string{"10.0.0.1:8848", "10.0.0.2:8848", "10.0.0.3:8848"})
}

func TestParseSourceSettings(t *testing.T) {
	props := flatten.NewProperties(map[string]string{
		"spring.config.nacos.server":                   "10.0.0.1:8848,10.0.0.2:8848",
		"spring.config.nacos.namespace":                "ns-settings",
		"spring.config.nacos.username":                 "u-settings",
		"spring.config.nacos.password":                 "p-settings",
		"spring.config.nacos.timeout":                  "8s",
		"spring.config.nacos.scheme":                   "https",
		"spring.config.nacos.context-path":             "/custom",
		"spring.config.nacos.grpc-port":                "9848",
		"spring.config.nacos.log-dir":                  "/var/log/nacos",
		"spring.config.nacos.cache-dir":                "/var/cache/nacos",
		"spring.config.nacos.log-level":                "warn",
		"spring.config.nacos.tls.enabled":              "true",
		"spring.config.nacos.tls.cert-file":            "/certs/client.crt",
		"spring.config.nacos.tls.key-file":             "/certs/client.key",
		"spring.config.nacos.tls.ca-file":              "/certs/ca.crt",
		"spring.config.nacos.tls.server-name":          "nacos.internal",
		"spring.config.nacos.tls.insecure-skip-verify": "true",
	})
	cs, err := parseSource("app.yaml?namespace=ns-override&timeoutMs=2000&group=G&format=yaml&retryMs=10", props)
	assert.That(t, err).Nil()
	assert.That(t, cs.Servers).Equal([]string{"10.0.0.1:8848", "10.0.0.2:8848"})
	assert.That(t, cs.Namespace).Equal("ns-override")
	assert.That(t, cs.Username).Equal("u-settings")
	assert.That(t, cs.Password).Equal("p-settings")
	assert.That(t, cs.Timeout).Equal(2 * time.Second)
	assert.That(t, cs.Scheme).Equal("https")
	assert.That(t, cs.ContextPath).Equal("/custom")
	assert.That(t, cs.GRPCPort).Equal(uint64(9848))
	assert.That(t, cs.LogDir).Equal("/var/log/nacos")
	assert.That(t, cs.CacheDir).Equal("/var/cache/nacos")
	assert.That(t, cs.LogLevel).Equal("warn")
	assert.That(t, cs.TLS.Enabled).True()
	assert.That(t, cs.TLS.CertFile).Equal("/certs/client.crt")
	assert.That(t, cs.TLS.KeyFile).Equal("/certs/client.key")
	assert.That(t, cs.TLS.CAFile).Equal("/certs/ca.crt")
	assert.That(t, cs.TLS.ServerName).Equal("nacos.internal")
	assert.That(t, cs.TLS.InsecureSkipVerify).True()
	assert.That(t, cs.dataID).Equal("app.yaml")
	assert.That(t, cs.group).Equal("G")
	assert.That(t, cs.format).Equal("yaml")
	assert.That(t, cs.retryMs).Equal(10)

	// A partial settings block fails at bind time, not silently with zero settings.
	partial := flatten.NewProperties(map[string]string{"spring.config.nacos.tls.enabled": "true"})
	_, err = parseSource("app.yaml", partial)
	assert.Error(t, err).Matches("bind nacos settings")

	// Without a settings block the legacy URL form is used; a path-only source
	// still needs its host part.
	_, err = parseSource("app.yaml", nil)
	assert.That(t, err).NotNil()
}

func TestLoadWithStorageBindsSettings(t *testing.T) {
	props := flatten.NewProperties(map[string]string{"spring.config.nacos.server": "127.0.0.1:8848"})
	src := "app.properties"
	cs, err := parseSource(src, props)
	assert.That(t, err).Nil()
	fake := &fakeConfigClient{data: "greeting=hello\n"}
	c := newNacosCtrl()
	c.clients[clientKey(cs)] = fake
	defer c.Close()

	m, err := c.Load(context.Background(), false, src, props)
	assert.That(t, err).Nil()
	assert.That(t, m["greeting"]).Equal("hello")
	assert.That(t, fake.listens).Equal(1)
}

// newCtrlWithFake pre-seeds the controller's client cache for source so
// clientFor returns the fake without any network.
func newCtrlWithFake(source string, fake *fakeConfigClient) (*nacosCtrl, error) {
	cs, err := parseSource(source, nil)
	if err != nil {
		return nil, err
	}
	c := newNacosCtrl()
	c.clients[clientKey(cs)] = fake
	return c, nil
}

func TestLoadProperties(t *testing.T) {
	c, err := newCtrlWithFake("127.0.0.1:8848/app.properties", &fakeConfigClient{data: "greeting=hello\nnum=42\n"})
	assert.That(t, err).Nil()
	m, err := c.Load(context.Background(), false, "127.0.0.1:8848/app.properties", nil)
	assert.That(t, err).Nil()
	assert.That(t, m["greeting"]).Equal("hello")
	assert.That(t, m["num"]).Equal("42")
}

func TestLoadOptionalSkipsOnFetchFailureAndEmpty(t *testing.T) {
	// optional:true turns a fetch error into a skip, not a startup failure.
	c, err := newCtrlWithFake("127.0.0.1:8848/app.properties", &fakeConfigClient{getErr: errutil.Explain(nil, "down")})
	assert.That(t, err).Nil()
	m, err := c.Load(context.Background(), true, "127.0.0.1:8848/app.properties", nil)
	assert.That(t, err).Nil()
	assert.That(t, len(m)).Equal(0)

	// Same for an empty-but-present config.
	c2, err := newCtrlWithFake("127.0.0.1:8848/app.properties", &fakeConfigClient{})
	assert.That(t, err).Nil()
	m2, err := c2.Load(context.Background(), true, "127.0.0.1:8848/app.properties", nil)
	assert.That(t, err).Nil()
	assert.That(t, len(m2)).Equal(0)

	// Non-optional propagates both.
	_, err = c.Load(context.Background(), false, "127.0.0.1:8848/app.properties", nil)
	assert.That(t, err).NotNil()
	_, err = c2.Load(context.Background(), false, "127.0.0.1:8848/app.properties", nil)
	assert.That(t, err).NotNil()
}

func TestLoadParseErrorPropagates(t *testing.T) {
	// Content that does not parse as the declared format must fail the load.
	c, err := newCtrlWithFake("127.0.0.1:8848/app.json", &fakeConfigClient{data: "{not-json"})
	assert.That(t, err).Nil()
	_, err = c.Load(context.Background(), false, "127.0.0.1:8848/app.json", nil)
	assert.That(t, err).NotNil()
}

func TestLoadInvalidSourceFailsBeforeClient(t *testing.T) {
	c := newNacosCtrl()
	_, err := c.Load(context.Background(), false, "127.0.0.1:8848", nil)
	assert.That(t, err).NotNil()
	// No client was created for the malformed source.
	assert.That(t, len(c.clients)).Equal(0)
}

func TestListenerRegisteredOncePerSource(t *testing.T) {
	fake := &fakeConfigClient{data: "a=1\n"}
	c, err := newCtrlWithFake("127.0.0.1:8848/app.properties", fake)
	assert.That(t, err).Nil()
	// Two Loads of the same source (refresh re-loads every import): the
	// listener is registered exactly once — Nacos dedup keys are per
	// client+group+dataId and a second ListenConfig would double-fire.
	for i := 0; i < 2; i++ {
		_, err = c.Load(context.Background(), false, "127.0.0.1:8848/app.properties", nil)
		assert.That(t, err).Nil()
	}
	assert.That(t, fake.listens).Equal(1)
}

func TestListenerInstallRetriedUntilItSucceeds(t *testing.T) {
	// A failed ListenConfig must not leave hot-reload off until some unrelated
	// Load — which may never come. The install keeps retrying in the background
	// until it succeeds.
	fake := &fakeConfigClient{data: "a=1\n", listenErr: errutil.Explain(nil, "listen down")}
	src := "127.0.0.1:8848/app.properties?retryMs=10"
	c, err := newCtrlWithFake(src, fake)
	assert.That(t, err).Nil()
	defer c.Close()

	_, err = c.Load(context.Background(), false, src, nil)
	assert.That(t, err).Nil() // load itself succeeds; only listening failed
	assert.That(t, fake.listensCount()).Equal(0)

	// No second Load: the background retry installs on its own.
	fake.mu.Lock()
	fake.listenErr = nil
	fake.mu.Unlock()

	deadline := time.Now().Add(5 * time.Second)
	for fake.listensCount() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	assert.That(t, fake.listensCount()).Equal(1)
}

func TestListenerSeparatePerGroupAndDataID(t *testing.T) {
	// Dedup is per client+group+dataId: different targets each get a listener.
	fake := &fakeConfigClient{data: "a=1\n"}
	c, err := newCtrlWithFake("127.0.0.1:8848/app.properties", fake)
	assert.That(t, err).Nil()
	for _, src := range []string{
		"127.0.0.1:8848/app.properties",
		"127.0.0.1:8848/app.properties?group=OTHER",
		"127.0.0.1:8848/other.properties",
	} {
		_, err = c.Load(context.Background(), false, src, nil)
		assert.That(t, err).Nil()
	}
	assert.That(t, fake.listens).Equal(3)
}

func TestOnChangeCallbackIsSafeBeforeAppStart(t *testing.T) {
	// A push delivered before the app started must be dropped harmlessly
	// (gs.RefreshProperties errors; the fire-and-check path ignores it).
	fake := &fakeConfigClient{data: "a=1\n"}
	c, err := newCtrlWithFake("127.0.0.1:8848/app.properties", fake)
	assert.That(t, err).Nil()
	_, err = c.Load(context.Background(), false, "127.0.0.1:8848/app.properties", nil)
	assert.That(t, err).Nil()
	assert.That(t, fake.onChange).NotNil()
	fake.onChange("ns", "DEFAULT_GROUP", "app.properties", "a=2\n")
}

func TestCloseClosesClientsAndDropsCaches(t *testing.T) {
	fake := &fakeConfigClient{data: "a=1\n"}
	c, err := newCtrlWithFake("127.0.0.1:8848/app.properties", fake)
	assert.That(t, err).Nil()
	_, err = c.Load(context.Background(), false, "127.0.0.1:8848/app.properties", nil)
	assert.That(t, err).Nil()

	c.Close()
	assert.That(t, fake.closes).Equal(1)
	c.clientMu.Lock()
	assert.That(t, len(c.clients)).Equal(0)
	c.clientMu.Unlock()
	c.watch.mu.Lock()
	assert.That(t, len(c.watch.listened)).Equal(0)
	assert.That(t, c.watch.ctx.Err()).Nil() // next generation already minted
	c.watch.mu.Unlock()

	// Close is safe to call twice.
	c.Close()
	assert.That(t, fake.closes).Equal(1)
}

func TestRearmOnNextLoadAfterClose(t *testing.T) {
	// After a Close, the next Load must re-arm the listener generation and
	// re-register the listener on the (fresh) client of the new generation.
	fake1 := &fakeConfigClient{data: "a=1\n"}
	src := "127.0.0.1:8848/app.properties"
	c, err := newCtrlWithFake(src, fake1)
	assert.That(t, err).Nil()
	_, err = c.Load(context.Background(), false, src, nil)
	assert.That(t, err).Nil()
	c.Close()

	fake2 := &fakeConfigClient{data: "a=2\n"}
	cs, err := parseSource(src, nil)
	assert.That(t, err).Nil()
	c.clientMu.Lock()
	c.clients[clientKey(cs)] = fake2 // the new generation's client
	c.clientMu.Unlock()

	m, err := c.Load(context.Background(), false, src, nil)
	assert.That(t, err).Nil()
	assert.That(t, m["a"]).Equal("2")
	assert.That(t, fake2.listens).Equal(1)
	assert.That(t, fake1.listens).Equal(1) // old client untouched

	c.watch.mu.Lock()
	live := c.watch.ctx.Err() == nil
	c.watch.mu.Unlock()
	assert.That(t, live).Equal(true)
}

// TestLoadRecordsRefreshReport pins the refresh-report wiring: Load records the
// source (password redacted), the delivered version and a ready state.
func TestLoadRecordsRefreshReport(t *testing.T) {
	src := "127.0.0.1:8848/app.properties?password=pw"
	c, err := newCtrlWithFake(src, &fakeConfigClient{data: "a=1\n"})
	assert.That(t, err).Nil()
	defer c.Close()

	m, err := c.Load(context.Background(), false, src, nil)
	assert.That(t, err).Nil()

	reps := c.Reports()
	assert.That(t, len(reps)).Equal(1)
	r := reps[0]
	assert.That(t, r.Item).Equal("config")
	assert.That(t, r.Source).Equal(netutil.RedactURL(src))
	assert.That(t, strings.Contains(r.Source, "pw")).False()
	assert.That(t, r.Version).Equal(refresh.MapVersion(m))
	assert.That(t, r.State).Equal(refresh.StateReady)
}
