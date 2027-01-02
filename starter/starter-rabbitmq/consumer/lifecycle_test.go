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

	amqp "github.com/rabbitmq/amqp091-go"
	"go-spring.org/spring/gs"
	"go-spring.org/starter-rabbitmq/internal/amqptest"
)

type readySignal chan struct{}

func (r readySignal) TriggerAndWait() <-chan struct{} { return r }

func readyNow() gs.ReadySignal {
	ch := make(chan struct{})
	close(ch)
	return readySignal(ch)
}

// dialTestPeer opens a real connection to the in-process AMQP peer.
func dialTestPeer(t *testing.T) *amqp.Connection {
	t.Helper()
	srv, err := amqptest.Start()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	conn, err := amqp.Dial(srv.URL())
	if err != nil {
		t.Fatal(err)
	}
	return conn
}

func TestRunStopsOnContextCancelAndStop(t *testing.T) {
	for _, via := range []string{"ctx", "stop"} {
		t.Run(via, func(t *testing.T) {
			conn := dialTestPeer(t)
			c := &Consumer{}
			c.conn.Store(conn)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			done := make(chan error, 1)
			go func() { done <- c.Run(ctx, readyNow()) }()

			deadline := time.Now().Add(2 * time.Second)
			for {
				c.mu.Lock()
				started := c.cancel != nil
				c.mu.Unlock()
				if started {
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("consumer did not start")
				}
				time.Sleep(time.Millisecond)
			}

			if via == "ctx" {
				cancel()
			} else if err := c.Stop(context.Background()); err != nil {
				t.Fatalf("Stop: %v", err)
			}
			select {
			case err := <-done:
				if err != nil {
					t.Fatalf("Run: %v", err)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("Run did not return")
			}

			if via == "ctx" && conn.IsClosed() {
				t.Fatal("connection closed by Run; Stop owns teardown")
			}
			if via == "stop" && !conn.IsClosed() {
				t.Fatal("connection not closed by Stop")
			}
			if err := c.Stop(context.Background()); err != nil {
				t.Fatalf("Stop: %v", err)
			}
			// A nil error here also proves the connection was closed only
			// once: closing a real connection twice answers ErrClosed.
			if err := c.Stop(context.Background()); err != nil {
				t.Fatalf("second Stop: %v", err)
			}
			if !conn.IsClosed() {
				t.Fatal("connection not closed after Stop")
			}
		})
	}
}
