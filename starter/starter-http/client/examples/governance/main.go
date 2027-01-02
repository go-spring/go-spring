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

// Package main is starter-http/client's governance example: outbound timeout,
// retry, circuit-breaker and rate-limit rules are read from conf/*.properties
// through FileSources and update the running client without a restart.
package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"sync/atomic"
	"time"

	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	"go-spring.org/cloud/smoke"
	"go-spring.org/log"
	_ "go-spring.org/starter-http/client"
	"go-spring.org/starter-http/client/examples/basic/proto"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/goutil"
)

const (
	addrGuarded = "127.0.0.1:9483"
	slowDelay   = 500 * time.Millisecond
)

// backend is the in-process guarded server. Its modes are flipped by the smoke
// while the client runs: slow makes a call exceed a tight timeout, failOnce
// fails exactly one attempt to exercise retry.
type backend struct {
	slow     atomic.Bool
	failOnce atomic.Int32
}

var srv = &backend{}

func (b *backend) handler(w http.ResponseWriter, r *http.Request) {
	if n := b.failOnce.Load(); n > 0 && b.failOnce.CompareAndSwap(n, n-1) {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	if b.slow.Load() {
		select {
		case <-time.After(slowDelay):
		case <-r.Context().Done():
			return
		}
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = fmt.Fprintf(w,
		`{"message":"Hello, %s!","servedBy":"guarded","traceParent":""}`,
		r.URL.Query().Get("name"))
}

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("/greet", srv.handler)
	goutil.Go(log.RootFields(), func(ctx context.Context) {
		_ = http.ListenAndServe(addrGuarded, mux)
	}, goutil.InheritCancel)

	smoke.Run(runTest)
}

func runTest(ctx context.Context) {
	client := &proto.Client{Target: addrGuarded}
	call := func() error {
		_, _, err := client.Greet(ctx, &proto.GreetReq{Name: "Ada"})
		return err
	}
	slowCall := func() error {
		srv.slow.Store(true)
		defer srv.slow.Store(false)
		return call()
	}
	failOnce := func() error {
		srv.failOnce.Store(1)
		return call()
	}

	original := snapshotRules()
	fail := func(format string, args ...any) {
		restoreRules(original)
		smoke.Fail(format, args...)
	}

	if err := call(); err != nil {
		fail("baseline call: %v", err)
	}

	// Hot reload timeout: a tiny timeout makes the slow call fail with
	// ErrCallTimeout; a generous budget lets the same slow call through.
	if err := applyAndWait("conf/timeoutretry.properties", tinyTimeoutRule, func() error {
		err := slowCall()
		if !errors.Is(err, chain.ErrCallTimeout) && !errors.Is(err, context.DeadlineExceeded) {
			return errutil.Explain(nil, "want timeout, got %v", err)
		}
		return nil
	}); err != nil {
		fail("timeout rule hot reload: %v", err)
	}
	if err := applyAndWait("conf/timeoutretry.properties", generousTimeoutRule, func() error {
		return slowCall()
	}); err != nil {
		fail("timeout rule restore: %v", err)
	}

	// Hot reload retry: with retries off a one-shot 500 fails the call; with one
	// retry the same failure recovers on the second attempt.
	if err := applyAndWait("conf/timeoutretry.properties", noRetryRule, func() error {
		if err := failOnce(); err == nil {
			return errutil.Explain(nil, "call unexpectedly succeeded with retries disabled")
		}
		return nil
	}); err != nil {
		fail("retry-off rule hot reload: %v", err)
	}
	if err := applyAndWait("conf/timeoutretry.properties", retryOnceRule, func() error {
		if err := failOnce(); err != nil {
			return errutil.Explain(nil, "retry did not recover: %v", err)
		}
		return nil
	}); err != nil {
		fail("retry rule hot reload: %v", err)
	}

	// Hot reload breaker: threshold 1 trips on one timeout failure, so the next
	// call fast-fails with ErrCircuitOpen without reaching the backend.
	if err := applyAndWait("conf/timeoutretry.properties", tinyTimeoutRule, func() error {
		err := slowCall()
		if !errors.Is(err, chain.ErrCallTimeout) && !errors.Is(err, context.DeadlineExceeded) {
			return errutil.Explain(nil, "want timeout, got %v", err)
		}
		return nil
	}); err != nil {
		fail("timeout rule hot reload before breaker: %v", err)
	}
	if err := applyAndWait("conf/breaker.properties", tripBreakerRule, func() error {
		if err := slowCall(); errors.Is(err, chain.ErrCircuitOpen) {
			return nil
		}
		if err := slowCall(); errors.Is(err, chain.ErrCircuitOpen) {
			return nil
		}
		return errutil.Explain(nil, "breaker did not open on timeout failure")
	}); err != nil {
		fail("breaker hot rule opens the circuit: %v", err)
	}
	// A changed breaker document resets the breaker table; with healthy fast
	// calls the reset rule lets calls through again.
	if err := applyAndWait("conf/breaker.properties", noTripBreakerRule, func() error {
		return call()
	}); err != nil {
		fail("breaker reset: %v", err)
	}
	if err := applyAndWait("conf/timeoutretry.properties", generousTimeoutRule, func() error {
		return slowCall()
	}); err != nil {
		fail("timeout rule restore after breaker: %v", err)
	}

	// Rate limit: a rule pushed while running turns part of a burst away with
	// ErrRateLimited.
	if err := applyAndWait("conf/ratelimit.properties", tightRateLimitRule, func() error {
		time.Sleep(1100 * time.Millisecond)
		var rejected int
		for range 15 {
			err := call()
			if errors.Is(err, chain.ErrRateLimited) {
				rejected++
			} else if err != nil {
				return errutil.Explain(nil, "unexpected error: %v", err)
			}
		}
		if rejected == 0 {
			return errutil.Explain(nil, "rate limit did not reject any call")
		}
		return nil
	}); err != nil {
		fail("rate limit hot reload: %v", err)
	}

	restoreRules(original)
}

// applyAndWait rewrites the rule file until cond observes the new rule holding.
// The rewrite repeats so a filesystem event that raced the watcher's start is
// not lost.
func applyAndWait(path, body string, cond func() error) error {
	deadline := time.Now().Add(8 * time.Second)
	var last error
	for time.Now().Before(deadline) {
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			return err
		}
		if err := cond(); err == nil {
			return nil
		} else {
			last = err
		}
		time.Sleep(150 * time.Millisecond)
	}
	return errutil.Explain(nil, "deadline exceeded: %v", last)
}

func snapshotRules() map[string][]byte {
	paths := []string{"conf/timeoutretry.properties", "conf/breaker.properties", "conf/ratelimit.properties"}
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

const tinyTimeoutRule = `services[0].service=http:127.0.0.1:9483
services[0].rules[0].action.exact=-
services[0].rules[0].retry.max-retries=0
services[0].rules[0].timeout=50ms
`

const generousTimeoutRule = `services[0].service=http:127.0.0.1:9483
services[0].rules[0].action.exact=-
services[0].rules[0].retry.max-retries=1
services[0].rules[0].timeout=2s
`

const noRetryRule = `services[0].service=http:127.0.0.1:9483
services[0].rules[0].action.exact=-
services[0].rules[0].retry.max-retries=0
services[0].rules[0].timeout=2s
`

const retryOnceRule = `services[0].service=http:127.0.0.1:9483
services[0].rules[0].action.exact=-
services[0].rules[0].retry.max-retries=1
services[0].rules[0].timeout=2s
`

const tripBreakerRule = `services[0].service=http:127.0.0.1:9483
services[0].rules[0].action.exact=-
services[0].rules[0].error-threshold=1
services[0].rules[0].open-duration=30s
`

const noTripBreakerRule = `services[0].service=http:127.0.0.1:9483
services[0].rules[0].action.exact=-
services[0].rules[0].error-threshold=100000
services[0].rules[0].open-duration=1s
`

const tightRateLimitRule = `services[0].service=http:127.0.0.1:9483
services[0].rules[0].action.exact=-
services[0].rules[0].rate-limit=2
`
