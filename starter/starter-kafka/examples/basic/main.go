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

// Package main is starter-kafka's basic example: publish a message through the
// messaging Publisher bean and consume it back through the consumer server.
// Governance and observability each live in their own sibling example.
package main

import (
	"context"
	"fmt"
	"time"

	"go-spring.org/cloud/messaging"
	"go-spring.org/cloud/smoke"
	"go-spring.org/spring/gs"
	_ "go-spring.org/starter-kafka/consumer"
	_ "go-spring.org/starter-kafka/producer"
)

const topic = "hello"

type recvHandler struct {
	received chan<- string
}

func (h *recvHandler) Handle(_ context.Context, _ string, m *messaging.Message) error {
	select {
	case h.received <- string(m.Payload):
	default:
	}
	return nil
}

type Service struct {
	Pub messaging.Publisher `autowire:"b"`
}

func main() {
	received := make(chan string, 4)
	gs.Provide(&recvHandler{received: received}).As[messaging.Handler]()
	gs.Provide(&Service{}).As[gs.Rooter]()

	smoke.Run(func(ctx context.Context, ts *struct {
		Service *Service `autowire:""`
	}) {
		runTest(ctx, ts, received)
	})
}

func runTest(ctx context.Context, ts *struct {
	Service *Service `autowire:""`
}, received <-chan string) {
	s := ts.Service
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()

	// Let consumer group assignment settle before publishing.
	time.Sleep(3 * time.Second)

	if err := s.Pub.Publish(ctx, topic, &messaging.Message{Payload: []byte("value")}); err != nil {
		smoke.Fail("publish: %v", err)
	}
	select {
	case body := <-received:
		if body != "value" {
			smoke.Fail("consume mismatch: body=%q", body)
		}
		fmt.Printf("kafka: publish/consume %q OK\n", body)
	case <-ctx.Done():
		smoke.Fail("consume timed out: %v", ctx.Err())
	}
}
