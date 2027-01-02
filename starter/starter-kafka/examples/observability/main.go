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

// Package main is starter-kafka's observability example: a publish/consume
// round trip with the actuator probes, OTel traces/metrics and access logs.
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
	_ "go-spring.org/starter-kafka/consumer"
	_ "go-spring.org/starter-kafka/producer"
	_ "go-spring.org/starter-otel"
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
	gs.Provide(&Service{})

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

	health()
	observability()
}

func health() {
	const base = "http://127.0.0.1:9370"
	smoke.Get(base + "/health").AssertStatus(http.StatusOK)
	smoke.Get(base + "/readyz").AssertStatus(http.StatusOK)
	fmt.Println("health: actuator probes UP (kafka health.Indicator aggregated)")
}

func observability() {
	if err := telemetry.Verify("http://127.0.0.1:9370/metrics", "go_goroutine_count", "kafka-example"); err != nil {
		smoke.Fail("%v", err)
	}
}
