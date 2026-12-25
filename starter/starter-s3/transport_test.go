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

package StarterS3

import (
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/minio/minio-go/v7"
	"go-spring.org/cloud/governance/capability/ratelimit"
	"go-spring.org/cloud/governance/dataplane/outbound"
	"go-spring.org/cloud/governance/dataplane/outbound/connpool"
	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
	"go-spring.org/cloud/traffic"
	"go-spring.org/stdlib/testing/assert"
)

// get runs one request through rt against url and drains the body, so the
// connection is returned to the pool exactly as a finished S3 call returns it.
func get(t *testing.T, rt http.RoundTripper, url string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, url, nil)
	assert.Error(t, err).Nil()
	resp, err := rt.RoundTrip(req)
	assert.Error(t, err).Nil()
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
}

// TestTransportMapsSettings pins the mapping of the shared pool block onto
// net/http's knobs: the active ceiling and the idle depth go on verbatim, and
// the global idle cap stays open so the per-host depth is the only limit.
func TestTransportMapsSettings(t *testing.T) {
	tr := NewTransport(connpool.Settings{MaxActive: 7, MaxIdle: 3, MaxLifetime: time.Minute})
	assert.That(t, tr.MaxConnsPerHost).Equal(7)
	assert.That(t, tr.MaxIdleConnsPerHost).Equal(3)
	assert.That(t, tr.MaxIdleConns).Equal(0)

	// The family's defaults, as a bare entry binds them.
	// The family's idle depth 0 crosses as net/http's "park nothing", not as
	// its own zero (which means the default of 2).
	def := NewTransport(connpool.Settings{MaxActive: 10, MaxIdle: 0})
	assert.That(t, def.MaxConnsPerHost).Equal(10)
	assert.That(t, def.MaxIdleConnsPerHost).Equal(-1)
}

// TestTransportStatsReuse proves the live accounting follows a connection
// through the pool's whole life: dialed and handed out, parked idle once the
// body is drained, taken off the idle stack again on the next request (a hit,
// no second dial).
func TestTransportStatsReuse(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()
	tr := NewTransport(connpool.Settings{MaxActive: 10, MaxIdle: 5})
	defer tr.CloseIdleConnections()

	get(t, tr, srv.URL)
	s := tr.Stats()
	assert.That(t, s.Dialed).Equal(uint64(1))
	assert.That(t, s.Hit).Equal(uint64(0))
	assert.That(t, s.Idle).Equal(1)
	assert.That(t, s.Active).Equal(0)
	assert.That(t, s.Endpoints).Equal(1)

	get(t, tr, srv.URL)
	s = tr.Stats()
	assert.That(t, s.Dialed).Equal(uint64(1))
	assert.That(t, s.Hit).Equal(uint64(1))
	assert.That(t, s.Idle).Equal(1)
	assert.That(t, s.Active).Equal(0)
}

// TestTransportStatsNoIdle proves MaxIdle=0 parks nothing: every request
// dials afresh and nothing is left on the idle stack.
func TestTransportStatsNoIdle(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
	defer srv.Close()
	tr := NewTransport(connpool.Settings{MaxIdle: 0})
	defer tr.CloseIdleConnections()

	get(t, tr, srv.URL)
	get(t, tr, srv.URL)
	s := tr.Stats()
	assert.That(t, s.Dialed).Equal(uint64(2))
	assert.That(t, s.Hit).Equal(uint64(0))
	assert.That(t, s.Idle).Equal(0)
	assert.That(t, s.Active).Equal(0)
}

// TestTransportActiveCeiling proves MaxActive is a real ceiling on
// connections in flight — concurrent requests beyond it queue for a release
// rather than dialling — and that a connection held mid-request counts as
// active.
func TestTransportActiveCeiling(t *testing.T) {
	var hold atomic.Bool
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
		if hold.Load() {
			<-release
		}
	}))
	defer srv.Close()
	tr := NewTransport(connpool.Settings{MaxActive: 1, MaxIdle: 1})
	defer tr.CloseIdleConnections()

	// First request parks one idle connection.
	get(t, tr, srv.URL)

	// Hold a request open: its connection is active, and a concurrent request
	// must wait for it instead of dialling a second.
	hold.Store(true)
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		get(t, tr, srv.URL)
	}()
	waitFor(t, func() bool { return tr.Stats().Active == 1 })
	go func() {
		defer wg.Done()
		get(t, tr, srv.URL)
	}()
	// The queued request has not been served while the first holds the only
	// connection.
	time.Sleep(50 * time.Millisecond)
	assert.That(t, tr.Stats().Dialed).Equal(uint64(1))
	close(release)
	wg.Wait()

	s := tr.Stats()
	assert.That(t, s.Dialed).Equal(uint64(1))
	assert.That(t, s.Idle).Equal(1)
	assert.That(t, s.Active).Equal(0)
}

// TestTransportStatsIdleRetired proves a connection closed while parked —
// here by CloseIdleConnections, the same path the idle timeout takes — leaves
// the accounting.
func TestTransportStatsIdleRetired(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
	defer srv.Close()
	tr := NewTransport(connpool.Settings{MaxIdle: 5})

	get(t, tr, srv.URL)
	assert.That(t, tr.Stats().Idle).Equal(1)
	tr.CloseIdleConnections()
	assert.That(t, tr.Stats().Idle).Equal(0)
	assert.That(t, tr.Stats().Endpoints).Equal(0)
}

// TestTransportStatsDialFailed proves a refused dial is counted as a failed
// acquire, and leaves no connection behind.
func TestTransportStatsDialFailed(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
	url := srv.URL
	srv.Close()

	tr := NewTransport(connpool.Settings{MaxIdle: 5})
	req, err := http.NewRequest(http.MethodGet, url, nil)
	assert.Error(t, err).Nil()
	_, err = tr.RoundTrip(req)
	assert.That(t, err != nil).True()
	s := tr.Stats()
	assert.That(t, s.DialFailed).Equal(uint64(1))
	assert.That(t, s.Dialed).Equal(uint64(0))
	assert.That(t, s.Idle+s.Active).Equal(0)
}

// TestTransportCountedUnderTLS proves a TLS layer over the dialed socket is
// resolved back onto the counted connection, so the accounting stays keyed on
// one object per connection.
func TestTransportCountedUnderTLS(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
	defer srv.Close()
	tr := NewTransport(connpool.Settings{MaxIdle: 5})
	defer tr.CloseIdleConnections()
	tr.TLSClientConfig = srv.Client().Transport.(*http.Transport).TLSClientConfig
	defer tr.CloseIdleConnections()

	get(t, tr, srv.URL)
	assert.That(t, tr.Stats().Idle).Equal(1)
	tr.CloseIdleConnections()
	assert.That(t, tr.Stats().Idle).Equal(0)
}

// poolRecorder is the Observer stand-in: it records the pools registered with
// it and drops them on unregister.
type poolRecorder struct {
	mu    sync.Mutex
	live  map[string]bool
	stats map[string]func() connpool.PoolStats
}

func (r *poolRecorder) RegisterPool(pool string, status func() connpool.PoolStats) func() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.live == nil {
		r.live = make(map[string]bool)
		r.stats = make(map[string]func() connpool.PoolStats)
	}
	r.live[pool] = true
	r.stats[pool] = status
	return func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		delete(r.live, pool)
	}
}

// TestClientRegistersPool proves the pool's metrics registration is wired by
// the constructor and unwired by Destroy — the one place each happens — and
// that the pool reported under the service label is the driver's own.
func TestClientRegistersPool(t *testing.T) {
	fact, err := ratelimit.NewFactory([]ratelimit.Provider{ratelimit.NewLocalProvider()})
	assert.Error(t, err).Nil()
	res, err := resilience.NewManager(fact)
	assert.Error(t, err).Nil()
	obs := &poolRecorder{}
	runtime := &outbound.Runtime{
		Resilience:   res,
		Traffic:      traffic.NewDefaultPropagator(traffic.DefaultBinding()),
		PoolObserver: obs,
	}

	dyn := NewDynamicTransport(NewTransport(connpool.Settings{MaxActive: 4, MaxIdle: 2}))
	c, err := NewClient(&minio.Client{}, dyn, Config{Endpoint: "127.0.0.1:9000"}, runtime)
	assert.Error(t, err).Nil()

	assert.That(t, obs.live).Equal(map[string]bool{"s3:127.0.0.1:9000": true})
	assert.That(t, obs.stats["s3:127.0.0.1:9000"]().MaxActive).Equal(4)

	assert.Error(t, c.Destroy()).Nil()
	assert.That(t, obs.live).Equal(map[string]bool{})
}

// TestClientWithoutPoolObserver proves a runtime that carries no pool
// observer registers nothing and still builds a complete client.
func TestClientWithoutPoolObserver(t *testing.T) {
	fact, err := ratelimit.NewFactory([]ratelimit.Provider{ratelimit.NewLocalProvider()})
	assert.Error(t, err).Nil()
	res, err := resilience.NewManager(fact)
	assert.Error(t, err).Nil()
	runtime := &outbound.Runtime{
		Resilience: res,
		Traffic:    traffic.NewDefaultPropagator(traffic.DefaultBinding()),
	}
	c, err := NewClient(&minio.Client{}, NewDynamicTransport(NewTransport(connpool.Settings{})), Config{Endpoint: "e"}, runtime)
	assert.Error(t, err).Nil()
	assert.That(t, c.stopPoolMetrics == nil).True()
	assert.Error(t, c.Destroy()).Nil()
}

// waitFor polls cond for a short while, failing the test when it never holds.
func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("condition not met in time")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// TestNewClientRejectsUnswappable proves a transport the wrapper cannot reach
// is a construction error, never a client handed out ungoverned.
func TestNewClientRejectsUnswappable(t *testing.T) {
	fact, err := ratelimit.NewFactory([]ratelimit.Provider{ratelimit.NewLocalProvider()})
	assert.Error(t, err).Nil()
	res, err := resilience.NewManager(fact)
	assert.Error(t, err).Nil()
	runtime := &outbound.Runtime{
		Resilience: res,
		Traffic:    traffic.NewDefaultPropagator(traffic.DefaultBinding()),
	}
	c, err := NewClient(&minio.Client{}, nil, Config{Endpoint: "e"}, runtime)
	assert.That(t, c == nil).True()
	assert.That(t, err != nil).True()
}
