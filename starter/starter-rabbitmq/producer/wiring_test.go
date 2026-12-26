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

package StarterRabbitMQProducer

import (
	"context"
	"testing"
	"time"

	"go-spring.org/cloud/actuator/health"
	"go-spring.org/cloud/messaging"
	"go-spring.org/spring/gs"
	"go-spring.org/starter-rabbitmq/internal/amqptest"
)

// TestWiringRegistersPublisherAndHealth pins the Module's bean names and
// TagArg pairing: the publisher and its health indicator both resolve over a
// real AMQP connection to the in-process test peer.
func TestWiringRegistersPublisherAndHealth(t *testing.T) {
	srv, err := amqptest.Start()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Close() })

	gs.Configure(func(app gs.App) {
		app.Property("spring.messaging.publisher.a.backend", "rabbitmq")
		app.Property("spring.messaging.publisher.a.url", srv.URL())
		app.Property("spring.messaging.publisher.a.heartbeat", "0s")
	}).RunTest(t, func(ts *struct {
		Pub messaging.Publisher `autowire:"a"`
		Ind *health.Indicator   `autowire:"rabbitmq-producer:a"`
	}) {
		if ts.Pub == nil {
			t.Fatal("publisher bean a is missing")
		}
		if ts.Ind == nil || ts.Ind.Name != "rabbitmq-producer:a" {
			t.Fatalf("health indicator = %#v, want rabbitmq-producer:a", ts.Ind)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if err := ts.Ind.Probe(ctx); err != nil {
			t.Fatalf("health probe against test peer: %v", err)
		}
	})
}
