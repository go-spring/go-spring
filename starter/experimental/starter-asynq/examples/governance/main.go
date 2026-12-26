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

// Package main is starter-asynq's governance example: outbound timeout, retry,
// circuit-breaker and rate-limit rules are read from conf/*.properties through
// FileSources and update the running producer without a restart.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/hibiken/asynq"
	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	"go-spring.org/cloud/smoke"
	"go-spring.org/spring/gs"
	StarterAsynqClient "go-spring.org/starter-asynq/client"
	StarterAsynqServer "go-spring.org/starter-asynq/server"
)

const taskType = "governance:greet"

// Service holds the producer and worker beans.
type Service struct {
	Client *StarterAsynqClient.Client `autowire:"a"`
	Server *StarterAsynqServer.Server `autowire:"asynq.server.a"`
}

// Init runs after gs field-injects both beans, so the handler registration
// sees a non-nil Server.
func (s *Service) Init() error {
	s.Server.RegisterHandler(taskType, func(ctx context.Context, task *asynq.Task) error {
		select {
		case completed <- string(task.Payload()):
		default:
		}
		return nil
	})
	return nil
}

func main() {
	gs.Provide(&Service{}).As[gs.Rooter]().Init((*Service).Init)

	smoke.Run(runTest)
}

var completed = make(chan string, 64)

func runTest(ctx context.Context, ts *struct {
	Service *Service `autowire:""`
}) {
	s := ts.Service
	call := func() error {
		_, err := s.Client.Enqueue(ctx, asynq.NewTask(taskType, []byte("hello")), asynq.Queue("default"))
		return err
	}

	original := snapshotRules()
	fail := func(format string, args ...any) {
		restoreRules(original)
		smoke.Fail(format, args...)
	}

	if err := call(); err != nil {
		fail("baseline enqueue: %v", err)
	}
	select {
	case msg := <-completed:
		if msg != "hello" {
			fail("handler payload mismatch: %q", msg)
		}
	case <-time.After(20 * time.Second):
		fail("worker did not process the baseline task")
	}

	// Hot reload timeout/retry: a tiny timeout expires the call context before
	// Redis is reached, and the client honors it; restoring the rule lets calls
	// through again.
	if err := applyAndWait("conf/timeoutretry.properties", tinyTimeoutRule, func() error {
		if !isTimeout(call()) {
			return fmt.Errorf("want timeout, got %v", call())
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
		if err := call(); !errors.Is(err, chain.ErrCircuitOpen) {
			return fmt.Errorf("want ErrCircuitOpen, got %v", err)
		}
		return nil
	}); err != nil {
		fail("breaker hot rule opens the circuit: %v", err)
	}
	// A changed breaker document resets the breaker table; restoring the timeout
	// budget at the same time lets calls through again.
	if err := applyRules(map[string]string{
		"conf/breaker.properties":      noTripBreakerRule,
		"conf/timeoutretry.properties": generousTimeoutRule,
	}, call); err != nil {
		fail("breaker reset: %v", err)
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
	fmt.Println("asynq governance OK")
}

// isTimeout reports whether err is a governed timeout. Asynq wraps the Redis
// driver's context error into a status string, so the message is checked after
// the typed sentinels.
func isTimeout(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, chain.ErrCallTimeout) || errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	return strings.Contains(err.Error(), "context deadline exceeded")
}

// applyRules rewrites rule files until cond observes the new rules holding.
// The rewrite repeats so a filesystem event that raced the watcher's start is
// not lost.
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
		time.Sleep(150 * time.Millisecond)
	}
	return fmt.Errorf("deadline exceeded: %v", last)
}

func applyAndWait(path, body string, cond func() error) error {
	return applyRules(map[string]string{path: body}, cond)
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

const tinyTimeoutRule = `services[0].service=asynq:127.0.0.1:6379
services[0].rules[0].action.exact=-
services[0].rules[0].retry.max-retries=0
services[0].rules[0].timeout=1ns
`

const generousTimeoutRule = `services[0].service=asynq:127.0.0.1:6379
services[0].rules[0].action.exact=-
services[0].rules[0].retry.max-retries=0
services[0].rules[0].timeout=2s
`

const tripBreakerRule = `services[0].service=asynq:127.0.0.1:6379
services[0].rules[0].action.exact=-
services[0].rules[0].error-threshold=1
services[0].rules[0].open-duration=30s
`

const noTripBreakerRule = `services[0].service=asynq:127.0.0.1:6379
services[0].rules[0].action.exact=-
services[0].rules[0].error-threshold=100
services[0].rules[0].open-duration=1s
`

const tightRateLimitRule = `services[0].service=asynq:127.0.0.1:6379
services[0].rules[0].action.exact=-
services[0].rules[0].rate-limit=2
`
