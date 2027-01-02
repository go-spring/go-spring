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

	"go-spring.org/cloud/messaging"
	"go-spring.org/spring/gs"
	"go-spring.org/starter-rabbitmq/internal/amqptest"
)

// TestReconnectsAndResubscribes pins recovery: after the broker drops the
// connection, the consumer dials a fresh one and resubscribes every queue, and
// the health probe works again on the live connection.
func TestReconnectsAndResubscribes(t *testing.T) {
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
		Sub *Consumer `autowire:"messaging.consumer.a"`
	}) {
		waitFor(t, "initial subscription", func() bool { return srv.Consumes() >= 1 && srv.Accepted() >= 1 })

		old := ts.Sub.Conn()
		srv.DropClients()

		waitFor(t, "new connection", func() bool {
			conn := ts.Sub.Conn()
			return conn != nil && conn != old && !conn.IsClosed()
		})
		waitFor(t, "resubscription", func() bool { return srv.Accepted() >= 2 && srv.Consumes() >= 2 })

		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if err := ts.Sub.Ping(ctx); err != nil {
			t.Fatalf("Ping after reconnect: %v", err)
		}
	})
}

// waitFor polls cond until it holds or a short deadline expires.
func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}
