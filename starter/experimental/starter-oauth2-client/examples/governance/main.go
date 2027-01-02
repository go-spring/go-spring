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

// Package main is starter-oauth2-client's governance example: outbound
// timeout, retry and circuit-breaker rules are read from conf/*.properties
// through FileSources and update the running OAuth2 client's business
// transport without a restart. The rules target the registration's service
// label, oauth2:downstream.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"sync/atomic"
	"time"

	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	"go-spring.org/cloud/smoke"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	StarterOAuth2Client "go-spring.org/starter-oauth2-client"
	"go-spring.org/stdlib/goutil"
)

// issuedToken is the access token the stand-in authorization server hands out
// and the resource server expects to see on protected requests.
const issuedToken = "demo-access-token"

const slowDelay = 500 * time.Millisecond

// Service consumes the "downstream" registration defined under
// conf/app.properties.
type Service struct {
	Downstream *StarterOAuth2Client.Client `autowire:"downstream"`
}

// resourceBackend is the in-process protected server. The smoke flips its
// modes while the client runs: slow makes a call exceed a tight timeout,
// failOnce fails exactly one attempt to exercise retry.
type resourceBackend struct {
	slow     atomic.Bool
	failOnce atomic.Int32
}

var backend = &resourceBackend{}

// startAuthServer runs a minimal OIDC-discoverable authorization server on
// :9421.
func startAuthServer() error {
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"issuer":"http://127.0.0.1:9421","authorization_endpoint":"http://127.0.0.1:9421/oauth/authorize","token_endpoint":"http://127.0.0.1:9421/oauth/token"}`))
	})
	mux.HandleFunc("/oauth/token", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		w.Header().Set("Content-Type", "application/json")
		if r.PostForm.Get("grant_type") != "client_credentials" {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":"unsupported_grant_type"}`))
			return
		}
		_, _ = fmt.Fprintf(w, `{"access_token":%q,"token_type":"Bearer","expires_in":3600}`, issuedToken)
	})
	ln, err := net.Listen("tcp", "127.0.0.1:9421")
	if err != nil {
		return err
	}
	goutil.Go(log.RootFields(), func(ctx context.Context) { _ = http.Serve(ln, mux) }, goutil.InheritCancel)
	return nil
}

// startResourceServer runs the protected downstream API on :9422.
func startResourceServer() error {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/hello", func(w http.ResponseWriter, r *http.Request) {
		if !authorized(r) {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte("hello from protected resource"))
	})
	mux.HandleFunc("/api/slow", func(w http.ResponseWriter, r *http.Request) {
		if !authorized(r) {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if backend.slow.Load() {
			select {
			case <-time.After(slowDelay):
			case <-r.Context().Done():
				return
			}
		}
		_, _ = w.Write([]byte("slow response"))
	})
	mux.HandleFunc("/api/flaky", func(w http.ResponseWriter, r *http.Request) {
		if !authorized(r) {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if n := backend.failOnce.Load(); n > 0 && backend.failOnce.CompareAndSwap(n, n-1) {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte("recovered after retries"))
	})
	ln, err := net.Listen("tcp", "127.0.0.1:9422")
	if err != nil {
		return err
	}
	goutil.Go(log.RootFields(), func(ctx context.Context) { _ = http.Serve(ln, mux) }, goutil.InheritCancel)
	return nil
}

func authorized(r *http.Request) bool {
	return r.Header.Get("Authorization") == "Bearer "+issuedToken
}

func main() {
	if err := startAuthServer(); err != nil {
		smoke.Fail("start auth server: %v", err)
	}
	if err := startResourceServer(); err != nil {
		smoke.Fail("start resource server: %v", err)
	}

	gs.Provide(&Service{}).As[gs.Rooter]()

	smoke.Run(runTest)
}

func runTest(ctx context.Context, ts *struct {
	Service *Service `autowire:""`
}) {
	client := ts.Service.Downstream.HTTPClient()
	call := func(path string) error {
		resp, err := client.Get("http://127.0.0.1:9422" + path)
		if err != nil {
			return err
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return fmt.Errorf("status %d", resp.StatusCode)
		}
		return nil
	}
	slowCall := func() error {
		backend.slow.Store(true)
		defer backend.slow.Store(false)
		return call("/api/slow")
	}
	failOnce := func() error {
		backend.failOnce.Store(1)
		return call("/api/flaky")
	}

	original := snapshotRules()
	fail := func(format string, args ...any) {
		restoreRules(original)
		smoke.Fail(format, args...)
	}

	if err := call("/api/hello"); err != nil {
		fail("baseline request: %v", err)
	}

	// Hot reload timeout: a tiny timeout makes the slow call fail with
	// ErrCallTimeout; restoring the budget lets the same slow call through.
	if err := applyRules(map[string]string{"conf/timeoutretry.properties": tinyTimeoutRule}, func() error {
		if err := slowCall(); !errors.Is(err, chain.ErrCallTimeout) && !errors.Is(err, context.DeadlineExceeded) {
			return fmt.Errorf("want timeout, got %v", err)
		}
		return nil
	}); err != nil {
		fail("timeout rule hot reload: %v", err)
	}
	if err := applyRules(map[string]string{"conf/timeoutretry.properties": generousTimeoutRule}, func() error {
		return slowCall()
	}); err != nil {
		fail("timeout rule restore: %v", err)
	}

	// Hot reload retry: with retries off a one-shot 503 fails the call; with one
	// retry the same failure recovers on the second attempt.
	if err := applyRules(map[string]string{"conf/timeoutretry.properties": noRetryRule}, func() error {
		if err := failOnce(); err == nil {
			return fmt.Errorf("call unexpectedly succeeded with retries disabled")
		}
		return nil
	}); err != nil {
		fail("retry-off rule hot reload: %v", err)
	}
	if err := applyRules(map[string]string{"conf/timeoutretry.properties": retryOnceRule}, func() error {
		if err := failOnce(); err != nil {
			return fmt.Errorf("retry did not recover: %v", err)
		}
		return nil
	}); err != nil {
		fail("retry rule hot reload: %v", err)
	}

	// Hot reload breaker: threshold 1 trips on one timeout failure, so the next
	// call fast-fails with ErrCircuitOpen without reaching the resource server.
	if err := applyRules(map[string]string{"conf/timeoutretry.properties": tinyTimeoutRule}, func() error {
		if err := slowCall(); !errors.Is(err, chain.ErrCallTimeout) && !errors.Is(err, context.DeadlineExceeded) {
			return fmt.Errorf("want timeout, got %v", err)
		}
		return nil
	}); err != nil {
		fail("timeout rule hot reload before breaker: %v", err)
	}
	if err := applyRules(map[string]string{"conf/breaker.properties": tripBreakerRule}, func() error {
		if err := slowCall(); errors.Is(err, chain.ErrCircuitOpen) {
			return nil
		}
		if err := slowCall(); errors.Is(err, chain.ErrCircuitOpen) {
			return nil
		}
		return fmt.Errorf("breaker did not open on timeout failure")
	}); err != nil {
		fail("breaker hot rule opens the circuit: %v", err)
	}
	// A changed breaker document resets the breaker table; restoring the timeout
	// budget lets calls through again.
	if err := applyRules(map[string]string{
		"conf/breaker.properties":      noTripBreakerRule,
		"conf/timeoutretry.properties": generousTimeoutRule,
	}, func() error {
		return call("/api/hello")
	}); err != nil {
		fail("breaker reset: %v", err)
	}

	restoreRules(original)
	fmt.Println("governance OK: timeout/retry and breaker rules hot reloaded")
}

// applyRules rewrites the rule files until cond observes the new rules holding.
// The rewrite repeats so a filesystem event that raced the watcher's start is
// not lost.
func applyRules(files map[string]string, cond func() error) error {
	deadline := time.Now().Add(8 * time.Second)
	var last error
	for time.Now().Before(deadline) {
		for path, body := range files {
			if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
				return err
			}
		}
		if err := cond(); err == nil {
			return nil
		} else {
			last = err
		}
		time.Sleep(150 * time.Millisecond)
	}
	return fmt.Errorf("deadline exceeded: %v", last)
}

func snapshotRules() map[string][]byte {
	paths := []string{"conf/timeoutretry.properties", "conf/breaker.properties"}
	out := make(map[string][]byte, len(paths))
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			panic(err)
		}
		out[path] = data
	}
	return out
}

func restoreRules(files map[string][]byte) {
	for path, data := range files {
		_ = os.WriteFile(path, data, 0o600)
	}
}

const tinyTimeoutRule = `services[0].service=oauth2:downstream
services[0].rules[0].action.exact=-
services[0].rules[0].retry.max-retries=0
services[0].rules[0].timeout=50ms
`

const generousTimeoutRule = `services[0].service=oauth2:downstream
services[0].rules[0].action.exact=-
services[0].rules[0].retry.max-retries=1
services[0].rules[0].timeout=2s
`

const noRetryRule = `services[0].service=oauth2:downstream
services[0].rules[0].action.exact=-
services[0].rules[0].retry.max-retries=0
services[0].rules[0].timeout=2s
`

const retryOnceRule = `services[0].service=oauth2:downstream
services[0].rules[0].action.exact=-
services[0].rules[0].retry.max-retries=1
services[0].rules[0].timeout=2s
`

const tripBreakerRule = `services[0].service=oauth2:downstream
services[0].rules[0].action.exact=-
services[0].rules[0].error-threshold=1
services[0].rules[0].open-duration=30s
`

const noTripBreakerRule = `services[0].service=oauth2:downstream
services[0].rules[0].action.exact=-
services[0].rules[0].error-threshold=100000
services[0].rules[0].open-duration=1s
`
