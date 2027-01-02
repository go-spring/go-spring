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

// Package main is starter-elasticsearch's governance example: outbound
// timeout, retry, circuit-breaker and rate-limit rules are read from
// conf/*.properties through FileSources and update the running client without
// a restart.
package main

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"time"

	"go-spring.org/cloud/discovery"
	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	"go-spring.org/cloud/smoke"
	"go-spring.org/spring/gs"
	StarterElasticsearch "go-spring.org/starter-elasticsearch"
	"go-spring.org/stdlib/errutil"
)

const indexName = "starter-es-example"

type Service struct {
	ES *StarterElasticsearch.Client `autowire:"gov"`
}

func main() {
	gs.Provide(&Service{})

	smoke.Run(runTest)
}

func runTest(ctx context.Context, ts *struct {
	Service *Service             `autowire:""`
	Disco   *switchableDiscovery `autowire:"default"`
}) {
	es := ts.Service.ES
	disco := ts.Disco
	call := func() error {
		res, err := es.Get(indexName, "1")
		if err != nil {
			return err
		}
		defer func() { _ = res.Body.Close() }()
		if res.IsError() {
			return errutil.Explain(nil, "get status %s", res.Status())
		}
		_, err = io.Copy(io.Discard, res.Body)
		return err
	}
	// slowCall is a governed request long enough to exceed the hot-reloaded
	// timeout rule but short enough to succeed under the generous one: the
	// discovery backend routes it to a local server that answers after a delay.
	slowCall := func() error {
		res, err := es.Info(es.Info.WithContext(ctx))
		if err != nil {
			return err
		}
		defer func() { _ = res.Body.Close() }()
		_, err = io.Copy(io.Discard, res.Body)
		return err
	}

	realEndpoint := "127.0.0.1:9200"
	disco.set(discovery.Endpoint{Addr: realEndpoint, Healthy: true, Weight: 1})
	slowAddr, stopSlow := startSlowServer()
	defer stopSlow()
	defer disco.set(discovery.Endpoint{Addr: realEndpoint, Healthy: true, Weight: 1})

	original := snapshotRules()
	fail := func(format string, args ...any) {
		restoreRules(original)
		smoke.Fail(format, args...)
	}

	// Seed the document the governed Get calls read.
	idxRes, err := es.Index(indexName, strings.NewReader(`{"title":"hello"}`),
		es.Index.WithDocumentID("1"),
		es.Index.WithRefresh("true"))
	if err != nil || idxRes.IsError() {
		fail("seed index: err=%v res=%v", err, idxRes)
	}
	if idxRes != nil && idxRes.Body != nil {
		_ = idxRes.Body.Close()
	}

	if err := call(); err != nil {
		fail("baseline get: %v", err)
	}

	// Hot reload timeout/retry: a tiny timeout makes the slow request fail with
	// ErrCallTimeout; restoring the rule lets calls through again.
	disco.set(discovery.Endpoint{Addr: slowAddr, Healthy: true, Weight: 1})
	if err := applyAndWait("conf/timeoutretry.properties", tinyTimeoutRule, func() error {
		if err := slowCall(); !errors.Is(err, chain.ErrCallTimeout) && !errors.Is(err, context.DeadlineExceeded) {
			return errutil.Explain(nil, "want timeout, got %v", err)
		}
		return nil
	}); err != nil {
		fail("timeout rule hot reload: %v", err)
	}
	disco.set(discovery.Endpoint{Addr: realEndpoint, Healthy: true, Weight: 1})
	if err := applyAndWait("conf/timeoutretry.properties", generousTimeoutRule, call); err != nil {
		fail("timeout rule restore: %v", err)
	}

	// Hot reload breaker: threshold 1 trips on the timeout failure, so the next
	// call fast-fails with ErrCircuitOpen without reaching Elasticsearch.
	if err := applyAndWait("conf/breaker.properties", tripBreakerRule, func() error {
		return nil
	}); err != nil {
		fail("breaker rule hot reload: %v", err)
	}
	disco.set(discovery.Endpoint{Addr: slowAddr, Healthy: true, Weight: 1})
	if err := applyAndWait("conf/timeoutretry.properties", tinyTimeoutRule, func() error {
		if err := slowCall(); !errors.Is(err, chain.ErrCircuitOpen) {
			return errutil.Explain(nil, "want ErrCircuitOpen, got %v", err)
		}
		return nil
	}); err != nil {
		fail("breaker hot rule opens the circuit: %v", err)
	}
	// A changed breaker document resets the breaker table; restoring the timeout
	// budget lets calls through again.
	disco.set(discovery.Endpoint{Addr: realEndpoint, Healthy: true, Weight: 1})
	if err := applyAndWait("conf/breaker.properties", noTripBreakerRule, call); err != nil {
		fail("breaker reset: %v", err)
	}
	if err := applyAndWait("conf/timeoutretry.properties", generousTimeoutRule, call); err != nil {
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

// startSlowServer runs a fake Elasticsearch endpoint that answers Info after
// 400ms, so a tight timeout fails it while a generous one succeeds.
func startSlowServer() (string, func()) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(400 * time.Millisecond)
		w.Header().Set("X-Elastic-Product", "Elasticsearch")
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"name":"slow","version":{"number":"8.13.0"}}`)
	}))
	return strings.TrimPrefix(srv.URL, "http://"), srv.Close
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

const tinyTimeoutRule = `services[0].service=elasticsearch:es-cluster
services[0].rules[0].action.exact=-
services[0].rules[0].retry.max-retries=0
services[0].rules[0].timeout=100ms
`

const generousTimeoutRule = `services[0].service=elasticsearch:es-cluster
services[0].rules[0].action.exact=-
services[0].rules[0].retry.max-retries=1
services[0].rules[0].timeout=2s
`

const tripBreakerRule = `services[0].service=elasticsearch:es-cluster
services[0].rules[0].action.exact=-
services[0].rules[0].error-threshold=1
services[0].rules[0].open-duration=30s
`

const noTripBreakerRule = `services[0].service=elasticsearch:es-cluster
services[0].rules[0].action.exact=-
services[0].rules[0].error-threshold=100
services[0].rules[0].open-duration=1s
`

const tightRateLimitRule = `services[0].service=elasticsearch:es-cluster
services[0].rules[0].action.prefix=GET /starter-es-example
services[0].rules[0].rate-limit=2
`
