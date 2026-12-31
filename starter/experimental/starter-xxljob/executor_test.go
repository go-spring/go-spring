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

package StarterXXLJob

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/pem"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"go-spring.org/cloud/security"
	"go-spring.org/stdlib/testing/assert"
)

// newTestExecutor builds an Executor wired to a mock admin at adminURL; the
// admin records the raw /api/callback body for shape assertions.
func newTestExecutor(t *testing.T, adminURL string) (*Executor, *atomic.Value) {
	t.Helper()
	var lastBody atomic.Value
	admin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/callback" {
			var buf bytes.Buffer
			_, _ = buf.ReadFrom(r.Body)
			lastBody.Store(buf.Bytes())
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 200, "msg": nil})
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(admin.Close)
	if adminURL == "" {
		adminURL = admin.URL
	}
	e, err := newExecutor(context.Background(), "test", Config{AdminAddresses: []string{adminURL}})
	assert.Error(t, err).Nil()
	return e, &lastBody
}

// TestKillByJobIDNotLogID pins the /kill fix: the running table is keyed by
// jobId, so a kill whose jobId differs from the trigger's logId still finds
// and cancels the running task (the old code keyed by logId and never hit).
func TestKillByJobIDNotLogID(t *testing.T) {
	e, _ := newTestExecutor(t, "")
	cancelled := make(chan struct{})
	e.registry["sleepJob"] = func(ctx context.Context, _ string) error {
		<-ctx.Done()
		close(cancelled)
		return ctx.Err()
	}

	// Trigger jobId=2 with logId=2002 — different keys on purpose.
	body, _ := json.Marshal(TriggerParam{JobID: 2, LogID: 2002, ExecutorHandler: "sleepJob"})
	rec := httptest.NewRecorder()
	e.handleRun(rec, httptest.NewRequest(http.MethodPost, "/run", bytes.NewReader(body)))
	assert.That(t, rec.Code).Equal(http.StatusOK)

	// idleBeat by jobId must see the job running.
	rec = httptest.NewRecorder()
	ib, _ := json.Marshal(IdleBeatParam{JobID: 2})
	e.handleIdleBeat(rec, httptest.NewRequest(http.MethodPost, "/idleBeat", bytes.NewReader(ib)))
	var idle TriggerResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &idle)
	assert.That(t, idle.Code).Equal(500)

	// kill by jobId (not logId) must cancel the task.
	rec = httptest.NewRecorder()
	kb, _ := json.Marshal(KillParam{JobID: 2})
	e.handleKill(rec, httptest.NewRequest(http.MethodPost, "/kill", bytes.NewReader(kb)))
	var kill TriggerResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &kill)
	assert.That(t, kill.Code).Equal(200)

	select {
	case <-cancelled:
	case <-time.After(5 * time.Second):
		t.Fatal("kill by jobId did not cancel the task")
	}

	// After the run finishes, idleBeat must report idle again.
	time.Sleep(100 * time.Millisecond)
	rec = httptest.NewRecorder()
	e.handleIdleBeat(rec, httptest.NewRequest(http.MethodPost, "/idleBeat", bytes.NewReader(ib)))
	_ = json.Unmarshal(rec.Body.Bytes(), &idle)
	assert.That(t, idle.Code).Equal(200)
}

// TestCallbackPayloadShape pins the /api/callback body to the official
// HandleCallbackParam array shape, with logId carried through from the
// trigger even though the task was keyed by jobId.
func TestCallbackPayloadShape(t *testing.T) {
	e, lastBody := newTestExecutor(t, "")
	done := make(chan struct{})
	e.registry["demoJob"] = func(context.Context, string) error { close(done); return nil }

	body, _ := json.Marshal(TriggerParam{JobID: 7, LogID: 4242, LogDateTime: 1700000000000, ExecutorHandler: "demoJob"})
	rec := httptest.NewRecorder()
	e.handleRun(rec, httptest.NewRequest(http.MethodPost, "/run", bytes.NewReader(body)))
	<-done

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if raw, ok := lastBody.Load().([]byte); ok && len(raw) > 0 {
			var arr []HandleCallbackParam
			assert.Error(t, json.Unmarshal(raw, &arr)).Nil()
			assert.That(t, len(arr)).Equal(1)
			assert.That(t, arr[0].LogID).Equal(int64(4242))
			assert.That(t, arr[0].LogDateTime).Equal(int64(1700000000000))
			assert.That(t, arr[0].HandleCode).Equal(200)
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("callback body never arrived")
}

// TestHealthIndicatorNamedByInstance pins the instance-name convention: the
// indicator display name must be "xxljob:"+<instance name> (matching the bean
// name in starter.go), not the app-name — the two diverge when they differ.
func TestHealthIndicatorNamedByInstance(t *testing.T) {
	e, err := newExecutor(nil, "instance-a", Config{AppName: "some-app"})
	assert.Error(t, err).Nil()
	ind := e.Health()
	assert.String(t, ind.Name).Equal("xxljob:instance-a")
}

func TestPostAdmin(t *testing.T) {
	t.Run("success sends the JSON body and token to every admin", func(t *testing.T) {
		type request struct {
			path        string
			contentType string
			token       string
			body        RegistryParam
		}
		var mu sync.Mutex
		var got []request
		admin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var body RegistryParam
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			got = append(got, request{
				path:        r.URL.Path,
				contentType: r.Header.Get("Content-Type"),
				token:       r.Header.Get("XXL-JOB-ACCESS-TOKEN"),
				body:        body,
			})
			mu.Unlock()
			w.WriteHeader(http.StatusOK)
		}))
		defer admin.Close()
		e, err := newExecutor(nil, "test", Config{
			AdminAddresses: []string{admin.URL, admin.URL},
			AccessToken:    "secret",
		})
		assert.Error(t, err).Nil()
		err = e.postAdmin(context.Background(), "/api/registry", RegistryParam{
			RegistryGroup: "EXECUTOR",
			RegistryKey:   "app",
		})
		assert.Error(t, err).Nil()
		mu.Lock()
		defer mu.Unlock()
		assert.That(t, len(got)).Equal(2)
		for _, req := range got {
			assert.String(t, req.path).Equal("/api/registry")
			assert.String(t, req.contentType).Equal("application/json")
			assert.String(t, req.token).Equal("secret")
			assert.String(t, req.body.RegistryKey).Equal("app")
		}
	})

	t.Run("non-2xx and transport failures are returned after trying every admin", func(t *testing.T) {
		var failCalls, okCalls atomic.Int32
		fail := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			failCalls.Add(1)
			w.WriteHeader(http.StatusInternalServerError)
		}))
		defer fail.Close()
		healthy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			okCalls.Add(1)
			w.WriteHeader(http.StatusNoContent)
		}))
		defer healthy.Close()
		down := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
		downURL := down.URL
		down.Close()
		e, err := newExecutor(nil, "test", Config{AdminAddresses: []string{downURL, fail.URL, healthy.URL}})
		assert.Error(t, err).Nil()
		err = e.postAdmin(context.Background(), "/api/callback", []HandleCallbackParam{{LogID: 1}})
		assert.Error(t, err).Matches("returned 500")
		assert.Error(t, err).Matches("/api/callback")
		assert.That(t, failCalls.Load()).Equal(int32(1))
		assert.That(t, okCalls.Load()).Equal(int32(1))
	})
}

// TestAdminCallIsBounded pins the admin client's timeout: an admin that
// accepts the connection and never answers fails the call within
// adminTimeout, instead of hanging the registry loop and with it Stop.
func TestAdminCallIsBounded(t *testing.T) {
	// The mock holds every request until the test releases it: a server cannot
	// see a client give up while the request body is still unread, so the
	// handler cannot simply wait for its own ctx.
	release := make(chan struct{})
	hung := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
		<-release
	}))
	defer func() {
		close(release)
		hung.Close()
	}()
	old := adminTimeout
	adminTimeout = 50 * time.Millisecond
	t.Cleanup(func() { adminTimeout = old })

	e, err := newExecutor(context.Background(), "test", Config{AdminAddresses: []string{hung.URL}})
	assert.Error(t, err).Nil()
	start := time.Now()
	assert.Error(t, e.registryOnce(context.Background())).NotNil()
	assert.That(t, time.Since(start) < 2*time.Second).True("an unanswered admin must fail within the timeout")
}

// TestRegistryHonorsTLS proves the tls block reaches the admin connection: an
// admin behind a private certificate rejects the registry POST until
// tls.ca-file names it, and the executor's admin client is built by
// newExecutor from the block alone.
func TestRegistryHonorsTLS(t *testing.T) {
	admin := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer admin.Close()
	caFile := filepath.Join(t.TempDir(), "ca.pem")
	ca := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: admin.TLS.Certificates[0].Certificate[0]})
	assert.Error(t, os.WriteFile(caFile, ca, 0o600)).Nil()

	cfg := Config{AppName: "app", Port: 9999, AdminAddresses: []string{admin.URL}}
	e, err := newExecutor(nil, "test", cfg)
	assert.Error(t, err).Nil()
	// TLS off: the executor still owns its pool, a clone of the default
	// transport rather than the process-global one.
	assert.That(t, e.admin.Transport).NotNil()
	assert.That(t, e.admin.Transport == http.DefaultTransport).False()
	assert.That(t, e.registryOnce(context.Background()) != nil).True()

	cfg.TLS = security.TLSConfig{Enabled: true, CAFile: caFile}
	e, err = newExecutor(nil, "test", cfg)
	assert.Error(t, err).Nil()
	assert.Error(t, e.registryOnce(context.Background())).Nil()

	// A tls block that cannot be built fails the constructor, not every later call.
	cfg.TLS.CAFile = filepath.Join(t.TempDir(), "missing.pem")
	_, err = newExecutor(nil, "test", cfg)
	assert.Error(t, err).Matches("xxljob: build tls")
}

func TestAdminPostFailuresAreReturned(t *testing.T) {
	admin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer admin.Close()
	e, err := newExecutor(nil, "test", Config{
		AppName:        "app",
		Port:           9999,
		AdminAddresses: []string{admin.URL},
	})
	assert.Error(t, err).Nil()

	assert.Error(t, e.registryOnce(context.Background())).Matches("/api/registry returned 500")
	assert.Error(t, e.registryRemove(context.Background())).Matches("/api/registry/remove returned 500")
	assert.Error(t, e.callback(context.Background(), 1, 2, handlerResult{code: 200})).
		Matches("/api/callback returned 500")
}

func TestHealthProbesCallbackListener(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	e, err := newExecutor(nil, "probe", Config{Port: port})
	assert.Error(t, err).Nil()
	ind := e.Health()

	assert.Error(t, ind.Probe(context.Background())).Matches("not listening")
	e.listening.Store(true)
	go func() { _ = e.srv.Serve(ln) }()
	t.Cleanup(func() { _ = e.srv.Close() })

	deadline := time.Now().Add(5 * time.Second)
	for {
		err = ind.Probe(context.Background())
		if err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("probe never became healthy: %v", err)
		}
		time.Sleep(10 * time.Millisecond)
	}

	_ = e.srv.Close()
	assert.Error(t, ind.Probe(context.Background())).NotNil()
	e.listening.Store(false)
	assert.Error(t, ind.Probe(context.Background())).Matches("not listening")
}

// TestStopCancelsRunningTasks pins the lifecycle: Stop is the single shutdown
// point, cancels every task still tracked as running, and is safe to call
// again.
func TestStopCancelsRunningTasks(t *testing.T) {
	e, _ := newTestExecutor(t, "")
	e.srv = &http.Server{}
	started := make(chan struct{})
	cancelled := make(chan struct{})
	e.registry["waitJob"] = func(ctx context.Context, _ string) error {
		close(started)
		<-ctx.Done()
		close(cancelled)
		return ctx.Err()
	}

	body, _ := json.Marshal(TriggerParam{JobID: 3, LogID: 3003, ExecutorHandler: "waitJob"})
	rec := httptest.NewRecorder()
	e.handleRun(rec, httptest.NewRequest(http.MethodPost, "/run", bytes.NewReader(body)))
	assert.That(t, rec.Code).Equal(http.StatusOK)

	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("task did not start")
	}
	assert.Error(t, e.Stop(context.Background())).Nil()
	select {
	case <-cancelled:
	case <-time.After(5 * time.Second):
		t.Fatal("Stop did not cancel the running task")
	}
	// A second Stop must stay harmless.
	assert.Error(t, e.Stop(context.Background())).Nil()
}

// TestStopBeforeRunIsSafe pins the contract that Stop may run before Run
// reached serving: it skips registration cleanup, shuts the server down
// cleanly, and refuses a late registration loop.
func TestStopBeforeRunIsSafe(t *testing.T) {
	e, _ := newTestExecutor(t, "")
	e.srv = &http.Server{}
	assert.Error(t, e.Stop(context.Background())).Nil()
	if e.startRegistry(context.Background()) {
		t.Fatal("a Run racing Stop must not start a registration loop")
	}
}

// TestStopDeregistersAdmin pins the moved deregistration path: the loop started
// by Run is ended and the executor is removed from the admin in Stop.
func TestStopDeregistersAdmin(t *testing.T) {
	var mu sync.Mutex
	var paths []string
	admin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		paths = append(paths, r.URL.Path)
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	defer admin.Close()

	e, err := newExecutor(nil, "a", Config{
		AppName:          "app",
		Port:             19999,
		AdminAddresses:   []string{admin.URL},
		RegistryInterval: time.Hour,
	})
	assert.Error(t, err).Nil()
	if !e.startRegistry(context.Background()) {
		t.Fatal("startRegistry refused before Stop")
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		mu.Lock()
		registered := len(paths) > 0 && paths[0] == "/api/registry"
		mu.Unlock()
		if registered {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("registration never reached the admin")
		}
		time.Sleep(10 * time.Millisecond)
	}

	assert.Error(t, e.Stop(context.Background())).Nil()
	mu.Lock()
	defer mu.Unlock()
	var removed bool
	for _, p := range paths {
		if p == "/api/registry/remove" {
			removed = true
		}
	}
	assert.That(t, removed).True()
}
