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

	"go-spring.org/cloud/messaging"
	"go-spring.org/spring/gs"
	"go-spring.org/starter-rabbitmq/internal/amqptest"
)

// TestReconnectsAfterConnectionLoss pins recovery: after the broker drops the
// connection, the supervisor dials a fresh one, drops the channels cached on the
// dead connection, and a later Publish succeeds again.
func TestReconnectsAfterConnectionLoss(t *testing.T) {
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
		Pub *Publisher `autowire:"a"`
	}) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := ts.Pub.Publish(ctx, "q", &messaging.Message{Payload: []byte("before")}); err != nil {
			t.Fatalf("baseline Publish: %v", err)
		}
		old := ts.Pub.Conn()
		srv.DropClients()

		waitFor(t, "new connection", func() bool {
			conn := ts.Pub.Conn()
			return conn != nil && conn != old && !conn.IsClosed()
		})
		waitFor(t, "second connection", func() bool { return srv.Accepted() >= 2 })

		if err := ts.Pub.Publish(ctx, "q", &messaging.Message{Payload: []byte("after")}); err != nil {
			t.Fatalf("Publish after reconnect: %v", err)
		}
		if err := ts.Pub.Ping(ctx); err != nil {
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
