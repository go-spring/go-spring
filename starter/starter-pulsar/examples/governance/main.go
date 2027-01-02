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

// Package main is starter-pulsar's governance example: outbound timeout, retry,
// circuit-breaker and rate-limit rules are read from conf/*.properties through
// FileSources and update the running producer without a restart.
package main

import (
	"context"
	"errors"
	"os"
	"strings"
	"time"

	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	"go-spring.org/cloud/messaging"
	"go-spring.org/cloud/smoke"
	"go-spring.org/spring/gs"
	_ "go-spring.org/starter-pulsar/producer"
	"go-spring.org/stdlib/errutil"
)

const topic = "hello"

type Service struct {
	Pub messaging.Publisher `autowire:"b"`
}

func main() {
	gs.Provide(&Service{})

	smoke.Run(runTest)
}

func runTest(ctx context.Context, ts *struct {
	Service *Service `autowire:""`
}) {
	pub := func() error {
		pctx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		return ts.Service.Pub.Publish(pctx, topic, &messaging.Message{Payload: []byte("value")})
	}

	original := snapshotRules()
	fail := func(format string, args ...any) {
		restoreRules(original)
		smoke.Fail(format, args...)
	}

	if err := pub(); err != nil {
		fail("baseline publish: %v", err)
	}

	// Hot reload timeout/retry: a tiny timeout makes the publish fail with a
	// timeout; restoring the rule lets publishes through again.
	if err := applyRules(map[string]string{"conf/timeoutretry.properties": tinyTimeoutRule}, func() error {
		if err := pub(); err == nil || !isTimeout(err) {
			return errutil.Explain(nil, "want timeout, got %v", err)
		}
		return nil
	}); err != nil {
		fail("timeout rule hot reload: %v", err)
	}
	if err := applyRules(map[string]string{"conf/timeoutretry.properties": generousTimeoutRule}, func() error {
		return pub()
	}); err != nil {
		fail("timeout rule restore: %v", err)
	}

	// Hot reload breaker: threshold 1 trips on the timeout failure, so the next
	// publish fast-fails with ErrCircuitOpen.
	if err := applyRules(map[string]string{
		"conf/breaker.properties":      tripBreakerRule,
		"conf/timeoutretry.properties": tinyTimeoutRule,
	}, func() error {
		if err := pub(); !errors.Is(err, chain.ErrCircuitOpen) {
			return errutil.Explain(nil, "want ErrCircuitOpen, got %v", err)
		}
		return nil
	}); err != nil {
		fail("breaker hot rule opens the circuit: %v", err)
	}
	if err := applyRules(map[string]string{
		"conf/breaker.properties":      noTripBreakerRule,
		"conf/timeoutretry.properties": generousTimeoutRule,
	}, func() error {
		return pub()
	}); err != nil {
		fail("breaker reset: %v", err)
	}

	// Rate limit: a rule pushed while running turns part of a burst away with
	// ErrRateLimited.
	if err := applyRules(map[string]string{"conf/ratelimit.properties": tightRateLimitRule}, func() error {
		time.Sleep(1100 * time.Millisecond)
		var rejected int
		for range 15 {
			err := pub()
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

// applyRules rewrites the rule files until cond observes the new rules holding.
// The rewrite repeats so a filesystem event that raced the watcher's start is
// not lost.
func isTimeout(err error) bool {
	if errors.Is(err, chain.ErrCallTimeout) || errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "timeout") || strings.Contains(msg, "deadline")
}

func applyRules(files map[string]string, cond func() error) error {
	deadline := time.Now().Add(10 * time.Second)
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
		time.Sleep(200 * time.Millisecond)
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

const tinyTimeoutRule = `services[0].service=pulsar:pulsar://127.0.0.1:6650
services[0].rules[0].action.exact=-
services[0].rules[0].retry.max-retries=0
services[0].rules[0].timeout=1ns
`

const generousTimeoutRule = `services[0].service=pulsar:pulsar://127.0.0.1:6650
services[0].rules[0].action.exact=-
services[0].rules[0].retry.max-retries=1
services[0].rules[0].timeout=2s
`

const tripBreakerRule = `services[0].service=pulsar:pulsar://127.0.0.1:6650
services[0].rules[0].action.exact=-
services[0].rules[0].error-threshold=1
services[0].rules[0].open-duration=30s
`

const noTripBreakerRule = `services[0].service=pulsar:pulsar://127.0.0.1:6650
services[0].rules[0].action.exact=-
services[0].rules[0].error-threshold=100
services[0].rules[0].open-duration=1s
`

const tightRateLimitRule = `services[0].service=pulsar:pulsar://127.0.0.1:6650
services[0].rules[0].action.exact=-
services[0].rules[0].rate-limit=2
`
