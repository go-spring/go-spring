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
	_ "go-spring.org/starter-mqtt/consumer"
	_ "go-spring.org/starter-mqtt/producer"
	_ "go-spring.org/starter-otel"
)

const topic = "go-spring/hello"

// received carries payloads the consumer server delivered to the handler.
var received = make(chan string, 1)

type recvHandler struct{}

func (recvHandler) Handle(_ context.Context, _ string, m *messaging.Message) error {
	select {
	case received <- string(m.Payload):
	default:
	}
	return nil
}

// Service injects the outbound messaging bean the starter exports under the
// instance name "a".
type Service struct {
	Pub messaging.Publisher `autowire:"a"`
}

func init() {
	gs.Provide(&recvHandler{}).As[messaging.Handler]()
}

func main() {
	gs.Provide(&Service{}).As[gs.Rooter]()

	smoke.Run(runTest, "curl http://127.0.0.1:9370/readyz")
}

// publish sends one message to the topic through the outbound bean.
func (s *Service) publish(ctx context.Context, payload string) error {
	return s.Pub.Publish(ctx, topic, &messaging.Message{Payload: []byte(payload)})
}

func runTest(ctx context.Context, ts *struct {
	Service *Service `autowire:""`
}) {
	s := ts.Service

	// Let the consumer server establish its subscription before publishing.
	time.Sleep(2 * time.Second)
	if err := s.publish(ctx, "value"); err != nil {
		smoke.Fail("PUBLISH failed: %v", err)
	}

	select {
	case body := <-received:
		if body != "value" {
			smoke.Fail("CONSUME failed: body=%q", body)
		}
	case <-time.After(5 * time.Second):
		smoke.Fail("CONSUME failed: timed out")
	}

	smoke.Get("http://127.0.0.1:9370/health").AssertStatus(http.StatusOK)
	smoke.Get("http://127.0.0.1:9370/readyz").AssertStatus(http.StatusOK)
	fmt.Println("health: actuator probes UP on :9370")

	if err := telemetry.Verify("http://127.0.0.1:9370/metrics", "go_goroutine_count", "mqtt-example"); err != nil {
		smoke.Fail("%v", err)
	}
}
