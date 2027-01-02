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

// Package main is starter-cassandra's governance example: outbound timeout,
// retry, circuit-breaker and rate-limit rules are read from conf/*.properties
// through FileSources and update the running client without a restart.
package main

import (
	"context"
	"errors"
	"os"
	"time"

	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	"go-spring.org/cloud/smoke"
	"go-spring.org/spring/gs"
	StarterCassandra "go-spring.org/starter-cassandra"
	"go-spring.org/stdlib/errutil"
)

const (
	// The client dials the local slow proxy; the proxy forwards to the docker
	// compose Cassandra instance mapped on 19043. The rules key on the derived
	// service label cassandra:127.0.0.1:19042.
	listenAddr = "127.0.0.1:19042"
	targetAddr = "127.0.0.1:19043"
)

type Service struct {
	Client *StarterCassandra.Client `autowire:"a"`
}

func main() {
	proxy := startSlowProxy(listenAddr, targetAddr, "")

	gs.Provide(&Service{})

	smoke.Run(func(ctx context.Context, ts *struct {
		Service *Service `autowire:""`
	}) {
		runTest(ctx, ts, proxy)
	})
}

func runTest(ctx context.Context, ts *struct {
	Service *Service `autowire:""`
}, proxy *slowProxy) {
	client := ts.Service.Client
	quickCall := func() error {
		var name string
		return client.Query("SELECT cluster_name FROM system.local").Scan(ctx, &name)
	}
	slowCall := func() error {
		proxy.setSlow(true)
		defer proxy.setSlow(false)
		return quickCall()
	}

	original := snapshotRules()
	fail := func(format string, args ...any) {
		restoreRules(original)
		smoke.Fail(format, args...)
	}

	stmts := []string{
		"CREATE KEYSPACE IF NOT EXISTS demo WITH replication = {'class':'SimpleStrategy','replication_factor':1}",
		"CREATE TABLE IF NOT EXISTS demo.greetings (id int PRIMARY KEY, message text)",
	}
	for _, q := range stmts {
		if err := client.Exec(ctx, q); err != nil {
			fail("baseline exec: %v, q=%v", err, q)
		}
	}
	if err := client.Exec(ctx, "INSERT INTO demo.greetings (id, message) VALUES (1, 'hello') IF NOT EXISTS"); err != nil {
		fail("baseline insert: %v", err)
	}
	var msg string
	if err := client.Query("SELECT message FROM demo.greetings WHERE id = 1").Scan(ctx, &msg); err != nil || msg != "hello" {
		fail("baseline query: err=%v msg=%v", err, msg)
	}

	// Hot reload timeout: a tiny timeout makes the slow query fail with
	// ErrCallTimeout (gocql cancels on ctx); a generous budget lets it through.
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

	// Hot reload breaker: threshold 1 trips on one timeout failure, so the next
	// call fast-fails with ErrCircuitOpen without reaching Cassandra.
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
	// A changed breaker document resets the breaker table; restoring the timeout
	// budget lets calls through again.
	if err := applyAndWait("conf/breaker.properties", noTripBreakerRule, func() error {
		return quickCall()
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
			err := quickCall()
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

const tinyTimeoutRule = `services[0].service=cassandra:127.0.0.1:19042
services[0].rules[0].action.exact=-
services[0].rules[0].retry.max-retries=0
services[0].rules[0].timeout=50ms
`

const generousTimeoutRule = `services[0].service=cassandra:127.0.0.1:19042
services[0].rules[0].action.exact=-
services[0].rules[0].retry.max-retries=1
services[0].rules[0].timeout=2s
`

const tripBreakerRule = `services[0].service=cassandra:127.0.0.1:19042
services[0].rules[0].action.exact=-
services[0].rules[0].error-threshold=1
services[0].rules[0].open-duration=30s
`

const noTripBreakerRule = `services[0].service=cassandra:127.0.0.1:19042
services[0].rules[0].action.exact=-
services[0].rules[0].error-threshold=100000
services[0].rules[0].open-duration=1s
`

const tightRateLimitRule = `services[0].service=cassandra:127.0.0.1:19042
services[0].rules[0].action.exact=-
services[0].rules[0].rate-limit=2
`
