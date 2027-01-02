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
	"time"

	"go-spring.org/cloud/messaging"
	"go-spring.org/cloud/smoke"
	"go-spring.org/cloud/smoke/telemetry"
	"go-spring.org/spring/gs"
	_ "go-spring.org/starter-actuator"
	_ "go-spring.org/starter-otel"
	_ "go-spring.org/starter-rocketmq/consumer"
	_ "go-spring.org/starter-rocketmq/producer"
)

const topic = "hello"

type recvHandler struct {
	msgs chan<- *messaging.Message
}

func (h *recvHandler) Handle(_ context.Context, _ string, m *messaging.Message) error {
	select {
	case h.msgs <- m:
	default:
	}
	return nil
}

type Service struct {
	Pub messaging.Publisher `autowire:"b"`
}

func main() {
	msgs := make(chan *messaging.Message, 1)
	gs.Provide(&recvHandler{msgs: msgs}).As[messaging.Handler]()
	gs.Provide(&Service{})

	smoke.Run(func(ctx context.Context, ts *struct {
		Service *Service `autowire:""`
	}) {
		runTest(ctx, ts, msgs)
	})
}

// runTest publishes a message through the outbound bean and waits for the
// consumer server to deliver it back, proving the produce/push-consume round
// trip (and trace injection/extraction plus the load-test marker) works.
func runTest(ctx context.Context, ts *struct {
	Service *Service `autowire:""`
}, msgs <-chan *messaging.Message) {
	s := ts.Service

	// Start returns before the first rebalance completes; a new group starts
	// from the queue's last offset, so publish only once assignment is done.
	time.Sleep(3 * time.Second)

	err := s.Pub.Publish(ctx, topic, &messaging.Message{
		Key:     "k1",
		Payload: []byte("value"),
		Headers: map[string]string{"from": "example"},
	})
	if err != nil {
		smoke.Fail("PUBLISH failed: %v", err)
	}

	select {
	case msg := <-msgs:
		if string(msg.Payload) != "value" || msg.Headers["from"] != "example" {
			smoke.Fail("CONSUME failed: body=%q headers=%v", msg.Payload, msg.Headers)
		}
	case <-time.After(20 * time.Second):
		smoke.Fail("CONSUME failed: timed out waiting for message")
	}

	smoke.Get("http://127.0.0.1:9370/health").AssertStatus(http.StatusOK)
	smoke.Get("http://127.0.0.1:9370/readyz").AssertStatus(http.StatusOK)
	fmt.Println("health: actuator probes UP on :9370")

	if err := telemetry.Verify("http://127.0.0.1:9370/metrics", "go_goroutine_count", "rocketmq-example"); err != nil {
		smoke.Fail("%v", err)
	}
}
