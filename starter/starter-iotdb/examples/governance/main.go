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

// Package main is starter-iotdb's governance example: outbound timeout,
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
	StarterIoTDB "go-spring.org/starter-iotdb"
	"go-spring.org/stdlib/errutil"
)

const (
	// The client dials the local slow proxy; the proxy forwards to the docker
	// compose IoTDB instance mapped on 16668. The rules key on the derived
	// service label iotdb:127.0.0.1:16667.
	listenAddr = "127.0.0.1:16667"
	targetAddr = "127.0.0.1:16668"
)

type Service struct {
	Client *StarterIoTDB.Client `autowire:"a"`
}

func main() {
	proxy := startSlowProxy(listenAddr, targetAddr, "SHOW DATABASES")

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
	c := ts.Service.Client
	quickCall := func() error {
		return c.Query(ctx, "SHOW DATABASES", func(rows *StarterIoTDB.Rows) error {
			for {
				ok, err := rows.Next(ctx)
				if err != nil {
					return err
				}
				if !ok {
					return nil
				}
			}
		})
	}
	slowCall := func() error {
		proxy.setAbort(true)
		proxy.setSlow(true)
		defer func() {
			proxy.setSlow(false)
			proxy.setAbort(false)
		}()
		return quickCall()
	}
	delayedCall := func() error {
		proxy.setSlow(true)
		defer proxy.setSlow(false)
		return quickCall()
	}

	original := snapshotRules()
	fail := func(format string, args ...any) {
		restoreRules(original)
		smoke.Fail(format, args...)
	}

	if err := quickCall(); err != nil {
		fail("baseline query: %v", err)
	}

	// Hot reload timeout: the IoTDB client ignores context cancellation and has
	// no read deadline, so the proxy aborts the stalled exchange after the
	// delay. The caller receives the transport error verbatim: chain.Run returns
	// the call error, while the access log carries the governance call_timeout
	// classification that check.sh asserts.
	if err := writeRuleAndSettle("conf/timeoutretry.properties", tinyTimeoutRule); err != nil {
		fail("timeout rule hot reload: %v", err)
	}
	if err := slowCall(); err == nil {
		fail("slow call unexpectedly succeeded under the tiny timeout rule")
	}
	if err := writeRuleAndSettle("conf/timeoutretry.properties", generousTimeoutRule); err != nil {
		fail("timeout rule restore: %v", err)
	}
	if err := delayedCall(); err != nil {
		fail("delayed call failed after timeout rule restore: %v", err)
	}
	if err := quickCall(); err != nil {
		fail("baseline after timeout rule restore: %v", err)
	}

	// Hot reload breaker: threshold 1 trips on one timeout failure, so the next
	// call fast-fails with ErrCircuitOpen without reaching IoTDB. A rejection is
	// returned verbatim by chain.Run, so the caller can assert it.
	if err := writeRuleAndSettle("conf/timeoutretry.properties", tinyTimeoutRule); err != nil {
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
	// A changed breaker document resets the breaker table.
	if err := applyAndWait("conf/breaker.properties", noTripBreakerRule, func() error {
		if err := quickCall(); err != nil {
			if errors.Is(err, chain.ErrCircuitOpen) {
				return errutil.Explain(nil, "breaker still open: %v", err)
			}
			return err
		}
		return nil
	}); err != nil {
		fail("breaker reset: %v", err)
	}
	if err := writeRuleAndSettle("conf/timeoutretry.properties", generousTimeoutRule); err != nil {
		fail("timeout rule restore after breaker: %v", err)
	}
	if err := delayedCall(); err != nil {
		fail("delayed call failed after breaker reset: %v", err)
	}
	if err := quickCall(); err != nil {
		fail("baseline after breaker reset: %v", err)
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

// writeRuleAndSettle writes a rule file and waits for the watcher to apply it.
// The slow call's failure can arrive as the transport error while the timeout
// classification lives in the access log, so there is no call-result signal to
// poll on; the settle window covers the file watcher.
func writeRuleAndSettle(path, body string) error {
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		return err
	}
	time.Sleep(time.Second)
	return nil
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

const tinyTimeoutRule = `services[0].service=iotdb:127.0.0.1:16667
services[0].rules[0].action.exact=-
services[0].rules[0].retry.max-retries=0
services[0].rules[0].timeout=50ms
`

const generousTimeoutRule = `services[0].service=iotdb:127.0.0.1:16667
services[0].rules[0].action.exact=-
services[0].rules[0].retry.max-retries=1
services[0].rules[0].timeout=2s
`

const tripBreakerRule = `services[0].service=iotdb:127.0.0.1:16667
services[0].rules[0].action.exact=-
services[0].rules[0].error-threshold=1
services[0].rules[0].open-duration=30s
`

const noTripBreakerRule = `services[0].service=iotdb:127.0.0.1:16667
services[0].rules[0].action.exact=-
services[0].rules[0].error-threshold=100000
services[0].rules[0].open-duration=1s
`

const tightRateLimitRule = `services[0].service=iotdb:127.0.0.1:16667
services[0].rules[0].action.exact=-
services[0].rules[0].rate-limit=2
`
