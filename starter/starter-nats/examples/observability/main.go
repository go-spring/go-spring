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

package main

import (
	"context"
	"fmt"
	"net/http"
	"sync/atomic"
	"time"

	"go-spring.org/cloud/messaging"
	"go-spring.org/cloud/smoke"
	"go-spring.org/cloud/smoke/telemetry"
	"go-spring.org/spring/gs"
	_ "go-spring.org/starter-actuator"
	_ "go-spring.org/starter-nats/consumer"
	_ "go-spring.org/starter-nats/producer"
	_ "go-spring.org/starter-otel"
)

// The single handler every consumer bean delivers to; the topic tells it which
// subscription produced the message.
type recvHandler struct {
	pubsub chan<- string
	counts *counts
}

// counts is what the test observes: deliveries from the queue group and
// deliveries that passed through the middleware bean.
type counts struct {
	queue int32
	mw    int32
}

func (h *recvHandler) Handle(_ context.Context, topic string, m *messaging.Message) error {
	switch topic {
	case "demo.pubsub":
		select {
		case h.pubsub <- string(m.Payload):
		default:
		}
	case "demo.queue":
		atomic.AddInt32(&h.counts.queue, 1)
	}
	return nil
}

// Service wires two outbound NATS instances, proving multi-instance wiring. The
// inbound consumers are separate server beans started by the framework.
type Service struct {
	Main messaging.Publisher `autowire:"main"`
	Work messaging.Publisher `autowire:"work"`
}

func main() {
	pubsub := make(chan string, 1)
	c := &counts{}
	gs.Provide(&recvHandler{pubsub: pubsub, counts: c}).As[messaging.Handler]()
	// One application middleware bean wraps every consumer's handler: consumers
	// inject it by type and run it inside Recover.
	gs.Provide(func() messaging.Middleware {
		return func(next messaging.Handler) messaging.Handler {
			return messaging.HandlerFunc(func(ctx context.Context, topic string, m *messaging.Message) error {
				atomic.AddInt32(&c.mw, 1)
				return next.Handle(ctx, topic, m)
			})
		}
	})
	gs.Provide(&Service{})

	smoke.Run(func(ctx context.Context, ts *struct {
		Service *Service `autowire:""`
	}) {
		runTest(ctx, ts, pubsub, c)
	})
}

func runTest(ctx context.Context, ts *struct {
	Service *Service `autowire:""`
}, pubsub <-chan string, c *counts) {
	s := ts.Service
	// Let the consumer server beans establish their subscriptions.
	time.Sleep(2 * time.Second)

	// Feature 1: core pub/sub through the messaging outbound bean; the consumer
	// server delivers to the single handler with the topic it came from.
	{
		if err := s.Main.Publish(ctx, "demo.pubsub", &messaging.Message{Payload: []byte("hello")}); err != nil {
			smoke.Fail("publish failed: %v", err)
		}
		select {
		case body := <-pubsub:
			if body != "hello" {
				smoke.Fail("pub/sub payload mismatch: %q", body)
			}
		case <-time.After(3 * time.Second):
			smoke.Fail("pub/sub timed out")
		}
	}

	// Feature 2: a queue group spread across two consumer beans — each message is
	// delivered to exactly one member of the group, so the counts must sum to n.
	{
		const n = 10
		for i := 0; i < n; i++ {
			if err := s.Work.Publish(ctx, "demo.queue", &messaging.Message{Payload: []byte("job")}); err != nil {
				smoke.Fail("queue publish failed: %v", err)
			}
		}
		deadline := time.After(3 * time.Second)
		for atomic.LoadInt32(&c.queue) < n {
			select {
			case <-deadline:
				smoke.Fail("queue group delivered %d/%d", atomic.LoadInt32(&c.queue), n)
			case <-time.After(20 * time.Millisecond):
			}
		}
	}

	// The middleware bean must wrap every consumer's handler.
	if atomic.LoadInt32(&c.mw) == 0 {
		smoke.Fail("middleware not applied: no delivery passed through it")
	}
	fmt.Printf("middleware: %d deliveries wrapped\n", atomic.LoadInt32(&c.mw))

	smoke.Get("http://127.0.0.1:9370/health").AssertStatus(http.StatusOK)
	smoke.Get("http://127.0.0.1:9370/readyz").AssertStatus(http.StatusOK)
	fmt.Println("health: actuator probes UP on :9370")

	if err := telemetry.Verify("http://127.0.0.1:9370/metrics", "go_goroutine_count", "nats-example"); err != nil {
		smoke.Fail("%v", err)
	}
}
