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

// Package main is starter-redigo's governance example: outbound timeout,
// retry, circuit-breaker and rate-limit rules are read from conf/*.properties
// through FileSources and update the running client without a restart.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/gomodule/redigo/redis"
	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	gredis "go-spring.org/cloud/redis"
	"go-spring.org/cloud/smoke"
	"go-spring.org/spring/gs"
	_ "go-spring.org/starter-redigo" // turns spring.redis.primary into a *gredis.Client
)

type Service struct {
	Redis *gredis.Client `autowire:"primary"`
}

func main() {
	gs.Provide(&Service{}).As[gs.Rooter]()

	smoke.Run(runTest, "the governance smoke runs once on startup and exits.")
}

func runTest(ctx context.Context, ts *struct {
	Service *Service `autowire:""`
}) {
	c := ts.Service.Redis
	defer c.Close()
	call := func() error {
		_, err := redis.Int(c.NewCommand("INCR", "gov-counter").Result(ctx))
		return err
	}
	// slowCall blocks server-side for half a second, long enough to exceed the
	// hot-reloaded timeout rule, and honors ctx through the governed read path.
	slowCall := func() error {
		_, err := c.NewCommand("BLPOP", "gov-missing", 0.5).Result(ctx)
		return err
	}

	original := snapshotRules()
	fail := func(format string, args ...any) {
		restoreRules(original)
		smoke.Fail(format, args...)
	}

	if err := call(); err != nil {
		fail("baseline INCR: %v", err)
	}

	// Hot reload timeout/retry: a tiny timeout makes the blocked BLPOP fail with
	// ErrCallTimeout; restoring the rule lets calls through again.
	if err := applyAndWait("conf/timeoutretry.properties", tinyTimeoutRule, func() error {
		err := slowCall()
		if !errors.Is(err, chain.ErrCallTimeout) && !errors.Is(err, context.DeadlineExceeded) &&
			!errors.Is(err, os.ErrDeadlineExceeded) {
			return fmt.Errorf("want timeout, got %v", err)
		}
		return nil
	}); err != nil {
		fail("timeout rule hot reload: %v", err)
	}
	if err := applyAndWait("conf/timeoutretry.properties", generousTimeoutRule, call); err != nil {
		fail("timeout rule restore: %v", err)
	}

	// Hot reload breaker: threshold 1 trips on the timeout failure, so the next
	// call fast-fails with ErrCircuitOpen without reaching Redis.
	if err := applyAndWait("conf/breaker.properties", tripBreakerRule, func() error {
		return nil
	}); err != nil {
		fail("breaker rule hot reload: %v", err)
	}
	if err := applyAndWait("conf/timeoutretry.properties", tinyTimeoutRule, func() error {
		if err := slowCall(); !errors.Is(err, chain.ErrCircuitOpen) {
			return fmt.Errorf("want ErrCircuitOpen, got %v", err)
		}
		return nil
	}); err != nil {
		fail("breaker hot rule opens the circuit: %v", err)
	}
	// A changed breaker document resets the breaker table; restoring the timeout
	// budget lets calls through again.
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
				return fmt.Errorf("unexpected error: %v", err)
			}
		}
		if rejected == 0 {
			return fmt.Errorf("rate limit did not reject any call")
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
	return fmt.Errorf("deadline exceeded: %v", last)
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

const tinyTimeoutRule = `services[0].service=redigo:127.0.0.1:6379
services[0].rules[0].action.exact=-
services[0].rules[0].retry.max-retries=0
services[0].rules[0].timeout=100ms
`

const generousTimeoutRule = `services[0].service=redigo:127.0.0.1:6379
services[0].rules[0].action.exact=-
services[0].rules[0].retry.max-retries=1
services[0].rules[0].timeout=2s
`

const tripBreakerRule = `services[0].service=redigo:127.0.0.1:6379
services[0].rules[0].action.exact=-
services[0].rules[0].error-threshold=1
services[0].rules[0].open-duration=30s
`

const noTripBreakerRule = `services[0].service=redigo:127.0.0.1:6379
services[0].rules[0].action.exact=-
services[0].rules[0].error-threshold=100
services[0].rules[0].open-duration=1s
`

const tightRateLimitRule = `services[0].service=redigo:127.0.0.1:6379
services[0].rules[0].action.exact=INCR
services[0].rules[0].rate-limit=2
`
