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

package StarterAdminUI

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"go-spring.org/cloud/security"
	"go-spring.org/spring/conf"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/starter"
	"go-spring.org/stdlib/flatten"
)

// newTestServer builds a server from cfg, failing the test when NewServer
// rejects it (e.g. an unreadable tls file).
func newTestServer(t *testing.T, cfg Config) *Server {
	t.Helper()
	s, err := NewServer(cfg)
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	return s
}

// The guard tests target Server.newHandler directly (the same handler Run
// installs behind http.Server) so they exercise the real wrap path without
// spinning up a listener or poller goroutine.

// TestGuardToken tests that a configured spring.admin-ui.token rejects
// requests without the bearer header (401) and admits requests with it (200).
func TestGuardToken(t *testing.T) {
	s := newTestServer(t, Config{Addr: "127.0.0.1:0", Token: "s3cret", Interval: 10 * time.Second, Timeout: time.Second})
	h := s.newHandler(context.Background())

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/status", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("without token: want 401, got %d", rec.Code)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/status", nil)
	req.Header.Set("Authorization", "Bearer s3cret")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("with token: want 200, got %d", rec.Code)
	}
}

// TestGuardBasicAuth tests that configured username/password rejects requests
// without credentials and admits correct Basic credentials.
func TestGuardBasicAuth(t *testing.T) {
	s := newTestServer(t, Config{Addr: "127.0.0.1:0", Username: "admin", Password: "pw", Interval: 10 * time.Second, Timeout: time.Second})
	h := s.newHandler(context.Background())

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/status", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("without credentials: want 401, got %d", rec.Code)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/status", nil)
	req.SetBasicAuth("admin", "pw")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("with credentials: want 200, got %d", rec.Code)
	}
}

// TestGuardDisabled tests that with no credentials configured the handler
// serves unauthenticated (the loopback/trust decision is the operator's).
func TestGuardDisabled(t *testing.T) {
	s := newTestServer(t, Config{Addr: "127.0.0.1:0", Interval: 10 * time.Second, Timeout: time.Second})
	h := s.newHandler(context.Background())

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/status", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("no guard: want 200, got %d", rec.Code)
	}
}

// TestRoutesExactRoot verifies that GET / serves the HTML dashboard while
// unknown paths (like /favicon.ico) return 404 instead of matching the root
// handler.
func TestRoutesExactRoot(t *testing.T) {
	s := newTestServer(t, Config{Addr: "127.0.0.1:0", Title: "Test Admin", Interval: 10 * time.Second, Timeout: time.Second})
	h := s.newHandler(context.Background())

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /: want 200, got %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "Test Admin") {
		t.Fatalf("GET / did not render dashboard: %s", rec.Body.String())
	}

	for _, path := range []string{"/favicon.ico", "/unknown", "/api/unknown"} {
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusNotFound {
			t.Fatalf("GET %s: want 404, got %d", path, rec.Code)
		}
	}
}

// TestConfigValidate checks cross-field auth rules and instance URL invariants.
func TestConfigValidate(t *testing.T) {
	cases := []struct {
		name    string
		cfg     Config
		wantErr string
	}{
		{
			name: "valid empty instances",
			cfg:  Config{Addr: ":9280"},
		},
		{
			name: "valid http and https with both basic pairs",
			cfg: Config{
				Addr:         ":9280",
				Username:     "admin",
				Password:     "pw",
				PollUsername: "ops",
				PollPassword: "secret",
				Instances:    []string{"http://10.0.0.1:9370", "https://10.0.0.2:9370/mgmt"},
			},
		},
		{
			name:    "half basic auth (username only)",
			cfg:     Config{Addr: ":9280", Username: "admin"},
			wantErr: "username and password",
		},
		{
			name:    "half poll basic auth (password only)",
			cfg:     Config{Addr: ":9280", PollPassword: "secret"},
			wantErr: "poll-username and poll-password",
		},
		{
			name:    "empty instance entry",
			cfg:     Config{Addr: ":9280", Instances: []string{""}},
			wantErr: "instances[0]",
		},
		{
			name:    "missing scheme",
			cfg:     Config{Addr: ":9280", Instances: []string{"10.0.0.1:9370"}},
			wantErr: "instances[0]",
		},
		{
			name:    "unsupported scheme",
			cfg:     Config{Addr: ":9280", Instances: []string{"ftp://10.0.0.1:9370"}},
			wantErr: "instances[0]",
		},
		{
			name:    "missing host",
			cfg:     Config{Addr: ":9280", Instances: []string{"http://"}},
			wantErr: "instances[0]",
		},
		{
			name:    "embedded credentials rejected",
			cfg:     Config{Addr: ":9280", Instances: []string{"http://user:pass@10.0.0.1:9370"}},
			wantErr: "must not embed credentials",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.cfg.Validate()
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("want error containing %q, got %v", tc.wantErr, err)
			}
		})
	}
}

// TestConfigExprRejectsNonPositiveDurations verifies that interval and timeout
// fail fast at bind time instead of silently falling back internally.
func TestConfigExprRejectsNonPositiveDurations(t *testing.T) {
	for _, tc := range []struct {
		name string
		key  string
		val  string
	}{
		{"zero interval", "spring.admin-ui.interval", "0s"},
		{"negative interval", "spring.admin-ui.interval", "-5s"},
		{"zero timeout", "spring.admin-ui.timeout", "0s"},
		{"negative timeout", "spring.admin-ui.timeout", "-1s"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := flatten.NewProperties(map[string]string{
				"spring.admin-ui.addr": "127.0.0.1:9280",
				tc.key:                 tc.val,
			})
			var cfg Config
			if err := conf.Bind(p, &cfg, "${spring.admin-ui}"); err == nil {
				t.Fatalf("%s=%s: want bind error, got nil", tc.key, tc.val)
			}
		})
	}
}

// TestPollOneReadsActuatorContract verifies that pollOne parses the exact JSON
// shapes produced by starter-actuator: /healthz, /readyz (including DEGRADED
// and per-component errors), /startupz, /info (with vcs.revision / vcs.time),
// and /components.
func TestPollOneReadsActuatorContract(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/healthz", "/startupz":
			_, _ = w.Write([]byte(`{"status":"UP"}`))
		case "/readyz":
			_, _ = w.Write([]byte(`{"status":"DEGRADED","components":{` +
				`"cache":{"status":"DOWN","error":"dial timeout"},` +
				`"db":{"status":"UP"}}}`))
		case "/info":
			_, _ = w.Write([]byte(`{"go":"go1.26.0","module":{"path":"example.com/app","version":"v1.2.3"},` +
				`"vcs":{"vcs.revision":"0123456789abcdef0123456789abcdef01234567","vcs.time":"2026-07-19T00:00:00Z"}}`))
		case "/components":
			_, _ = w.Write([]byte(`{"components":[` +
				`{"name":"lock-redis","kind":"lock","claims":[{"prefix":"${spring.lock}","backend":"redis"}],"configs":[]},` +
				`{"name":"config-file","kind":"config","claims":[],"configs":[]}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer ts.Close()

	s := newTestServer(t, Config{Addr: "127.0.0.1:0", Interval: 10 * time.Second, Timeout: time.Second})
	s.client = ts.Client()
	out := s.pollOne(context.Background(), ts.URL, time.Second)

	if out.Health != "UP" || out.Readiness != "DEGRADED" || out.Startup != "UP" {
		t.Fatalf("unexpected probe statuses: %+v", out)
	}
	if out.Error != "" {
		t.Fatalf("unexpected error: %q", out.Error)
	}
	if len(out.Components) != 2 || out.Components[0].Name != "cache" || out.Components[0].Error != "dial timeout" {
		t.Fatalf("unexpected readiness components: %+v", out.Components)
	}
	if out.Revision != "0123456789abcdef0123456789abcdef01234567" || out.BuildTime != "2026-07-19T00:00:00Z" {
		t.Fatalf("vcs build metadata not parsed: rev=%q time=%q", out.Revision, out.BuildTime)
	}
	if out.Module != "example.com/app" || out.Version != "v1.2.3" || out.GoVersion != "go1.26.0" {
		t.Fatalf("info metadata mismatch: %+v", out)
	}
	if len(out.Catalog) != 2 {
		t.Fatalf("want 2 catalog entries, got %d", len(out.Catalog))
	}
	if out.Catalog[0].Name != "config-file" || out.Catalog[1].Name != "lock-redis" {
		t.Fatalf("catalog not sorted by name: %+v", out.Catalog)
	}
	if got := out.Catalog[1].Claims; len(got) != 1 || got[0] != "${spring.lock} (backend=redis)" {
		t.Fatalf("unexpected claims: %v", got)
	}
}

// TestPollOneAuthAndStatusErrors verifies poll-token / poll-username+password
// headers against a guarded actuator, and confirms that 401 is reported clearly
// as an HTTP status error rather than a JSON decode error or silent UNKNOWN.
func TestPollOneAuthAndStatusErrors(t *testing.T) {
	okMux := http.NewServeMux()
	okMux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"status":"UP"}`))
	})
	okMux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"status":"UP"}`))
	})
	okMux.HandleFunc("GET /startupz", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"status":"UP"}`))
	})
	okMux.HandleFunc("GET /info", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"go":"go1.26"}`))
	})
	okMux.HandleFunc("GET /components", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"components":[]}`))
	})

	// Bearer-protected target.
	tokenTS := httptest.NewServer((security.Guard{Token: "act-tok"}).Wrap(okMux))
	defer tokenTS.Close()

	// Without credentials: HTTP 401 surfaced as clear error.
	sNoAuth := newTestServer(t, Config{Addr: "127.0.0.1:0", Interval: 10 * time.Second, Timeout: time.Second})
	sNoAuth.client = tokenTS.Client()
	out := sNoAuth.pollOne(context.Background(), tokenTS.URL, time.Second)
	if out.Health != "DOWN" || !strings.Contains(out.Error, "HTTP 401") {
		t.Fatalf("unauthenticated poll: want DOWN with HTTP 401, got health=%q err=%q", out.Health, out.Error)
	}

	// With matching poll-token: succeeds.
	sTok := newTestServer(t, Config{Addr: "127.0.0.1:0", PollToken: "act-tok", Interval: 10 * time.Second, Timeout: time.Second})
	sTok.client = tokenTS.Client()
	out = sTok.pollOne(context.Background(), tokenTS.URL, time.Second)
	if out.Health != "UP" || out.Readiness != "UP" || out.Error != "" {
		t.Fatalf("token poll failed: %+v", out)
	}

	// Basic-protected target.
	basicTS := httptest.NewServer((security.Guard{Username: "ops", Password: "pw"}).Wrap(okMux))
	defer basicTS.Close()

	sBasic := newTestServer(t, Config{Addr: "127.0.0.1:0", PollUsername: "ops", PollPassword: "pw", Interval: 10 * time.Second, Timeout: time.Second})
	sBasic.client = basicTS.Client()
	out = sBasic.pollOne(context.Background(), basicTS.URL, time.Second)
	if out.Health != "UP" || out.Readiness != "UP" || out.Error != "" {
		t.Fatalf("basic poll failed: %+v", out)
	}
}

// TestPollOneConcurrentEndpoints verifies that the 5 endpoints for one instance
// are fetched concurrently rather than sequentially.
func TestPollOneConcurrentEndpoints(t *testing.T) {
	const delay = 120 * time.Millisecond
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(delay):
		case <-r.Context().Done():
			return
		}
		_, _ = w.Write([]byte(`{"status":"UP"}`))
	}))
	defer ts.Close()

	s := newTestServer(t, Config{Addr: "127.0.0.1:0", Interval: 10 * time.Second, Timeout: time.Second})
	s.client = ts.Client()

	start := time.Now()
	out := s.pollOne(context.Background(), ts.URL, time.Second)
	elapsed := time.Since(start)

	if out.Health != "UP" {
		t.Fatalf("want UP, got %+v", out)
	}
	// Sequential would take >= 5 * 120ms = 600ms.
	if elapsed >= 4*delay {
		t.Fatalf("endpoints appear to be polled sequentially: elapsed=%v", elapsed)
	}
}

type testReadySignal struct {
	ready chan struct{}
}

func (r testReadySignal) TriggerAndWait() <-chan struct{} {
	close(r.ready)
	return r.ready
}

// TestStopCancelsInFlightPoll verifies that Stop immediately cancels an
// in-flight slow poll instead of waiting for Timeout or Interval.
func TestStopCancelsInFlightPoll(t *testing.T) {
	var inFlight atomic.Int32
	pollStarted := make(chan struct{}, 1)
	var polls atomic.Int32

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Seed poll succeeds quickly; the first background tick hangs until canceled.
		if polls.Add(1) <= endpointsPerInstance {
			_, _ = w.Write([]byte(`{"status":"UP"}`))
			return
		}
		if inFlight.Add(1) == 1 {
			select {
			case pollStarted <- struct{}{}:
			default:
			}
		}
		<-r.Context().Done()
	}))
	defer ts.Close()

	s := newTestServer(t, Config{
		Addr:      "127.0.0.1:0",
		Instances: []string{ts.URL},
		Interval:  50 * time.Millisecond,
		Timeout:   10 * time.Second,
	})
	s.client = ts.Client()

	sig := testReadySignal{ready: make(chan struct{})}
	runErr := make(chan error, 1)
	go func() {
		runErr <- s.Run(context.Background(), sig)
	}()

	<-sig.ready
	// Wait until the background pollLoop has entered a hanging request.
	select {
	case <-pollStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("background poll never started")
	}

	start := time.Now()
	if err := s.Stop(context.Background()); err != nil {
		t.Fatalf("Stop failed: %v", err)
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("Stop blocked on in-flight poll: elapsed=%v", elapsed)
	}
	if err := <-runErr; err != nil {
		t.Fatalf("Run returned error: %v", err)
	}
}

// TestDashboardRendersSummaryDetailsAndShortRev checks the HTML summary line,
// DEGRADED styling, collapsible catalog details, and truncated git revision.
func TestDashboardRendersSummaryDetailsAndShortRev(t *testing.T) {
	s := newTestServer(t, Config{Addr: "127.0.0.1:0", Title: "Cluster", Interval: 10 * time.Second, Timeout: time.Second})
	s.snapshot = []instanceStatus{
		{
			Base:      "http://10.0.0.1:9370",
			Health:    "UP",
			Readiness: "UP",
			Startup:   "UP",
			Revision:  "0123456789abcdef0123456789abcdef01234567",
			Catalog:   []catalogEntry{{Name: "lock-redis", Kind: "lock"}},
		},
		{
			Base:      "http://10.0.0.2:9370",
			Health:    "UP",
			Readiness: "DEGRADED",
			Startup:   "UP",
		},
		{
			Base:      "http://10.0.0.3:9370",
			Health:    "DOWN",
			Readiness: "DOWN",
			Startup:   "DOWN",
			Error:     "connection refused",
		},
	}
	s.polledAt = time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)

	rec := httptest.NewRecorder()
	s.newHandler(context.Background()).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("want 200, got %d", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		"3 instances",
		"1 UP",
		"1 DEGRADED",
		"1 DOWN",
		"pill degraded",
		`class="row-degraded"`,
		`class="row-down"`,
		`<details class="catalog">`,
		"<summary>1 components</summary>",
		`title="0123456789abcdef0123456789abcdef01234567"`,
		"rev: 01234567",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("dashboard missing %q\nbody:\n%s", want, body)
		}
	}
}

// TestComponentRegistered verifies the starter declares itself in the component
// catalog so /components and gs-schema can discover it.
func TestComponentRegistered(t *testing.T) {
	for _, d := range starter.Descriptors() {
		if d.Name == "admin-ui" {
			if d.Kind != "admin-ui" {
				t.Fatalf("want kind admin-ui, got %q", d.Kind)
			}
			if len(d.Claims) != 1 || d.Claims[0].Prefix != "${spring.admin-ui}" {
				t.Fatalf("unexpected claims: %+v", d.Claims)
			}
			return
		}
	}
	t.Fatal("admin-ui component descriptor not registered")
}

// TestActivationNoAddr tests the activation contract: with no
// spring.admin-ui.addr property the starter registers no gs.Server bean at
// all (default-off, matching starter-actuator).
func TestActivationNoAddr(t *testing.T) {
	gs.RunTest(t, func(s *struct {
		Servers []gs.Server `autowire:"?"`
	}) {
		for _, sv := range s.Servers {
			if _, ok := sv.(*Server); ok {
				t.Fatalf("admin-ui server must not exist without spring.admin-ui.addr")
			}
		}
	})
}

// TestActivationAddrSet tests that configuring spring.admin-ui.addr assembles
// and runs the server bean.
func TestActivationAddrSet(t *testing.T) {
	gs.Configure(func(app gs.App) {
		app.Property("spring.admin-ui.addr", "127.0.0.1:19385")
	}).RunTest(t, func(s *struct {
		Servers []gs.Server `autowire:""`
	}) {
		var admin *Server
		for _, sv := range s.Servers {
			if v, ok := sv.(*Server); ok {
				admin = v
			}
		}
		if admin == nil {
			t.Fatalf("admin-ui server must exist when spring.admin-ui.addr is set")
		}
	})
}

// TestPollTransportClonesDefault verifies the polling transport owns its pool
// while keeping http.DefaultTransport's proxy and dial behavior.
func TestPollTransportClonesDefault(t *testing.T) {
	s := newTestServer(t, Config{
		Addr:      "127.0.0.1:0",
		Instances: []string{"http://a:1", "http://b:1"},
		Interval:  time.Second,
		Timeout:   time.Second,
	})
	tr, ok := s.client.Transport.(*http.Transport)
	if !ok {
		t.Fatalf("want *http.Transport, got %T", s.client.Transport)
	}
	if tr.Proxy == nil {
		t.Fatal("poll transport lost http.ProxyFromEnvironment")
	}
	if tr.MaxIdleConns != 2*endpointsPerInstance {
		t.Fatalf("want MaxIdleConns %d, got %d", 2*endpointsPerInstance, tr.MaxIdleConns)
	}
}

// TestNewServerTLSBadCA verifies an unreadable CA file fails construction
// rather than the first poll.
func TestNewServerTLSBadCA(t *testing.T) {
	_, err := NewServer(Config{
		Addr: "127.0.0.1:0",
		TLS:  security.TLSConfig{Enabled: true, CAFile: filepath.Join(t.TempDir(), "missing.pem")},
	})
	if err == nil || !strings.Contains(err.Error(), "admin-ui: tls") {
		t.Fatalf("want admin-ui: tls error, got %v", err)
	}
}

// TestPollAgainstHTTPSWithCustomCA verifies the tls block verifies an https
// actuator against its ca-file, and an untrusted one is reported DOWN.
func TestPollAgainstHTTPSWithCustomCA(t *testing.T) {
	certPath, keyPath := writeSelfSignedPair(t, t.TempDir())
	pair, err := tls.LoadX509KeyPair(certPath, keyPath)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"status":"UP"}`))
	}))
	ts.TLS = &tls.Config{Certificates: []tls.Certificate{pair}}
	ts.StartTLS()
	defer ts.Close()

	s := newTestServer(t, Config{
		Addr:      "127.0.0.1:0",
		Instances: []string{ts.URL},
		Interval:  time.Second,
		Timeout:   time.Second,
		TLS:       security.TLSConfig{Enabled: true, CAFile: certPath},
	})
	if st := s.pollOne(context.Background(), ts.URL, time.Second); st.Health != "UP" {
		t.Fatalf("want UP over TLS with custom CA, got %q (error: %s)", st.Health, st.Error)
	}

	plain := newTestServer(t, Config{Addr: "127.0.0.1:0", Interval: time.Second, Timeout: time.Second})
	if st := plain.pollOne(context.Background(), ts.URL, time.Second); st.Health != "DOWN" {
		t.Fatalf("want DOWN without trusted CA, got %q", st.Health)
	}
}

// TestRunServesDashboardOverTLS verifies the tls block also wraps the
// dashboard listener in TLS.
func TestRunServesDashboardOverTLS(t *testing.T) {
	certPath, keyPath := writeSelfSignedPair(t, t.TempDir())
	addr := freeAddr(t)
	s := newTestServer(t, Config{
		Addr:     addr,
		Interval: time.Second,
		Timeout:  time.Second,
		TLS:      security.TLSConfig{Enabled: true, CertFile: certPath, KeyFile: keyPath},
	})

	sig := testReadySignal{ready: make(chan struct{})}
	runErr := make(chan error, 1)
	go func() { runErr <- s.Run(context.Background(), sig) }()
	<-sig.ready

	caPEM, err := os.ReadFile(certPath)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(caPEM) {
		t.Fatal("failed to load test CA")
	}
	hc := &http.Client{
		Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool}},
		Timeout:   5 * time.Second,
	}
	var resp *http.Response
	for i := 0; i < 100; i++ {
		resp, err = hc.Get("https://" + addr + "/api/status")
		if err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err != nil {
		t.Fatalf("GET /api/status over TLS: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("want 200, got %d", resp.StatusCode)
	}

	if err := s.Stop(context.Background()); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if err := <-runErr; err != nil {
		t.Fatalf("Run: %v", err)
	}
}

// freeAddr reserves and releases a loopback port so the server can be
// addressed before Run binds it.
func freeAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	return addr
}

// writeSelfSignedPair writes a self-signed cert/key pair valid for 127.0.0.1.
func writeSelfSignedPair(t *testing.T, dir string) (certPath, keyPath string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "127.0.0.1"},
		IPAddresses:           []net.IP{net.ParseIP("127.0.0.1")},
		DNSNames:              []string{"127.0.0.1", "localhost"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth},
		IsCA:                  true,
		BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	certPath = filepath.Join(dir, "cert.pem")
	keyPath = filepath.Join(dir, "key.pem")
	if err := os.WriteFile(certPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyPath, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}), 0o600); err != nil {
		t.Fatal(err)
	}
	return certPath, keyPath
}
