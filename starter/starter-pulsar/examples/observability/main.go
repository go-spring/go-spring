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
	_ "go-spring.org/starter-pulsar/consumer"
	_ "go-spring.org/starter-pulsar/producer"
)

const topic = "hello"

var msgs = make(chan string, 1)

type recvHandler struct{}

func (recvHandler) Handle(_ context.Context, _ string, m *messaging.Message) error {
	select {
	case msgs <- string(m.Payload):
	default:
	}
	return nil
}

type Service struct {
	Pub messaging.Publisher `autowire:"b"`
}

func init() {
	gs.Provide(&recvHandler{}).As[messaging.Handler]()
}

func main() {
	gs.Provide(&Service{}).As[gs.Rooter]()

	smoke.Run(runTest, "Follow the README commands in another terminal.")
}

// publish sends one message through the outbound messaging bean (governed path).
func (s *Service) publish(ctx context.Context, value string) error {
	return s.Pub.Publish(ctx, topic, &messaging.Message{Payload: []byte(value)})
}

func runTest(ctx context.Context, ts *struct {
	Service *Service `autowire:""`
}) {
	s := ts.Service
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	// The consumer server is already subscribed; let the subscriber attach
	// before publishing (a new subscription would otherwise miss the message).
	time.Sleep(2 * time.Second)

	if err := s.publish(ctx, "value"); err != nil {
		smoke.Fail("PUBLISH failed: %v", err)
	}

	select {
	case body := <-msgs:
		if body != "value" {
			smoke.Fail("CONSUME failed: body=%q", body)
		}
	case <-ctx.Done():
		smoke.Fail("CONSUME failed: timed out: %v", ctx.Err())
	}

	smoke.Get("http://127.0.0.1:9370/health").AssertStatus(http.StatusOK)
	smoke.Get("http://127.0.0.1:9370/readyz").AssertStatus(http.StatusOK)
	fmt.Println("health: actuator probes UP on :9370")

	if err := telemetry.Verify("http://127.0.0.1:9370/metrics", "go_goroutine_count", "pulsar-example"); err != nil {
		smoke.Fail("%v", err)
	}
}
