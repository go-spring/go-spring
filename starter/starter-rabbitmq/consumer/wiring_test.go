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

package StarterRabbitMQConsumer

import (
	"context"
	"testing"
	"time"

	"go-spring.org/cloud/actuator/health"
	"go-spring.org/cloud/messaging"
	"go-spring.org/spring/gs"
	"go-spring.org/starter-rabbitmq/internal/amqptest"
)

// TestWiringRegistersConsumerAndHealth pins the Module's bean names and TagArg
// pairing: the server bean is named messaging.consumer.<name> and its health
// indicator resolves it by that full name (not the short entry name).
func TestWiringRegistersConsumerAndHealth(t *testing.T) {
	srv, err := amqptest.Start()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Close() })

	gs.Configure(func(app gs.App) {
		app.Property("spring.messaging.consumer.a.backend", "rabbitmq")
		app.Property("spring.messaging.consumer.a.url", srv.URL())
		app.Property("spring.messaging.consumer.a.heartbeat", "0s")
		app.Property("spring.messaging.consumer.a.topics", "t")
		app.Provide(func() messaging.Handler {
			return messaging.HandlerFunc(func(context.Context, string, *messaging.Message) error { return nil })
		})
	}).RunTest(t, func(ts *struct {
		Sub *Consumer         `autowire:"messaging.consumer.a"`
		Ind *health.Indicator `autowire:"rabbitmq-consumer:a"`
	}) {
		if ts.Sub == nil {
			t.Fatal("consumer bean messaging.consumer.a is missing")
		}
		if ts.Ind == nil || ts.Ind.Name != "rabbitmq-consumer:a" {
			t.Fatalf("health indicator = %#v, want rabbitmq-consumer:a", ts.Ind)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if err := ts.Ind.Probe(ctx); err != nil {
			t.Fatalf("health probe against test peer: %v", err)
		}
	})
}
