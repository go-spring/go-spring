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

// Package main is starter-rabbitmq's governance example: outbound timeout,
// retry, circuit-breaker and rate-limit rules are read from conf/*.properties
// through FileSources and update the running producer without a restart.
package main

import (
	"context"
	"errors"
	"os"
	"time"

	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	"go-spring.org/cloud/messaging"
	"go-spring.org/cloud/smoke"
	"go-spring.org/spring/gs"
	StarterRabbitMQProducer "go-spring.org/starter-rabbitmq/producer"
	"go-spring.org/stdlib/errutil"
)

const queueName = "hello"

type Service struct {
	Pub *StarterRabbitMQProducer.Publisher `autowire:"a"`
}

func main() {
	gs.Provide(&Service{})

	smoke.Run(runTest)
}

func runTest(ctx context.Context, ts *struct {
	Service *Service `autowire:""`
}) {
	s := ts.Service
	if ch, err := s.Pub.Conn().Channel(); err == nil {
		_, _ = ch.QueueDeclare(queueName, false, false, false, false, nil)
		_ = ch.Close()
	}
	pub := func() error {
		return s.Pub.Publish(ctx, queueName, &messaging.Message{Payload: []byte("value")})
	}

	original := snapshotRules()
	fail := func(format string, args ...any) {
		restoreRules(original)
		smoke.Fail(format, args...)
	}

	if err := pub(); err != nil {
		fail("baseline publish: %v", err)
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

	// RabbitMQ publish is a fire-and-forget hand-off: PublishWithContext ignores
	// the context, so a timeout cannot fail a publish synchronously (the
	// timeout/retry rule file is still wired and hot-reloaded). The breaker is
	// proven by arming a fault rule that fails the publish attempt inside the
	// executor: threshold 1 makes that first failure count and the next call
	// fast-fail with ErrCircuitOpen.
	if err := applyRules(map[string]string{
		"conf/breaker.properties": tripBreakerRule,
		"conf/fault.properties":   breakerFaultRule,
	}, func() error {
		err := pub()
		if errors.Is(err, chain.ErrCircuitOpen) {
			return nil
		}
		if err == nil {
			return errutil.Explain(nil, "publish unexpectedly succeeded while the fault rule was armed")
		}
		return errutil.Explain(nil, "want ErrCircuitOpen, got %v", err)
	}); err != nil {
		fail("breaker hot rule opens the circuit: %v", err)
	}

	restoreRules(original)
}

// applyRules rewrites the rule files until cond observes the new rules holding.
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
		time.Sleep(200 * time.Millisecond)
	}
	return errutil.Explain(nil, "deadline exceeded: %v", last)
}

func snapshotRules() map[string][]byte {
	paths := []string{"conf/timeoutretry.properties", "conf/breaker.properties", "conf/ratelimit.properties", "conf/fault.properties"}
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

const tinyTimeoutRule = `services[0].service=rabbitmq:amqp://guest:xxxxx@127.0.0.1:5672/
services[0].rules[0].action.exact=-
services[0].rules[0].retry.max-retries=0
services[0].rules[0].timeout=1ns
`

const generousTimeoutRule = `services[0].service=rabbitmq:amqp://guest:xxxxx@127.0.0.1:5672/
services[0].rules[0].action.exact=-
services[0].rules[0].retry.max-retries=1
services[0].rules[0].timeout=2s
`

const tripBreakerRule = `services[0].service=rabbitmq:amqp://guest:xxxxx@127.0.0.1:5672/
services[0].rules[0].action.exact=-
services[0].rules[0].error-threshold=1
services[0].rules[0].open-duration=30s
`

// breakerFaultRule arms one outbound fault rule that fails every publish
// attempt deterministically (rate=1), so the breaker sees a failure through
// the normal governed path.
const breakerFaultRule = `spring.fault.run-id=breaker-drill
spring.fault.client.rules[0].name=breaker-publish-error
spring.fault.client.rules[0].service=rabbitmq:amqp://guest:xxxxx@127.0.0.1:5672/
spring.fault.client.rules[0].error=generic
spring.fault.client.rules[0].class=permanent
spring.fault.client.rules[0].rate=1
`

const noTripBreakerRule = `services[0].service=rabbitmq:amqp://guest:xxxxx@127.0.0.1:5672/
services[0].rules[0].action.exact=-
services[0].rules[0].error-threshold=100
services[0].rules[0].open-duration=1s
`

const tightRateLimitRule = `services[0].service=rabbitmq:amqp://guest:xxxxx@127.0.0.1:5672/
services[0].rules[0].action.exact=-
services[0].rules[0].rate-limit=2
`
