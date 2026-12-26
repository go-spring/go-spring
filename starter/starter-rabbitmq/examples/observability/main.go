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

// Package main is starter-rabbitmq's observability example: publish through the
// managed Publisher and assert the actuator probes, OTel traces/metrics and the
// health indicator.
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
	StarterRabbitMQProducer "go-spring.org/starter-rabbitmq/producer"
)

const queueName = "hello"

type Service struct {
	Pub *StarterRabbitMQProducer.Publisher `autowire:"a"`
}

func main() {
	gs.Provide(&Service{}).As[gs.Rooter]()

	smoke.Run(runTest, "curl http://127.0.0.1:9370/readyz")
}

func runTest(ctx context.Context, ts *struct {
	Service *Service `autowire:""`
}) {
	s := ts.Service
	if ch, err := s.Pub.Conn.Channel(); err == nil {
		_, _ = ch.QueueDeclare(queueName, false, false, false, false, nil)
		_ = ch.Close()
	}
	if err := s.Pub.Publish(ctx, queueName, &messaging.Message{Payload: []byte("value")}); err != nil {
		smoke.Fail("managed PUBLISH failed: %v", err)
	}
	time.Sleep(100 * time.Millisecond)

	const base = "http://127.0.0.1:9370"
	smoke.Get(base + "/health").AssertStatus(http.StatusOK)
	smoke.Get(base + "/readyz").AssertStatus(http.StatusOK)
	fmt.Println("health: actuator probes UP on :9370")

	if err := telemetry.Verify(base+"/metrics", "go_goroutine_count", "rabbitmq-example"); err != nil {
		smoke.Fail("%v", err)
	}
}
