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
	"sync"
	"testing"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
	"go-spring.org/spring/gs"
)

type readySignal chan struct{}

func (r readySignal) TriggerAndWait() <-chan struct{} { return r }

func readyNow() gs.ReadySignal {
	ch := make(chan struct{})
	close(ch)
	return readySignal(ch)
}

type lifecycleAMQPConn struct {
	mu     sync.Mutex
	closes int
}

func (f *lifecycleAMQPConn) Channel() (*amqp.Channel, error) { return nil, nil }

func (f *lifecycleAMQPConn) Close() error {
	f.mu.Lock()
	f.closes++
	f.mu.Unlock()
	return nil
}

func (f *lifecycleAMQPConn) closeCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.closes
}

func TestRunStopsOnContextCancelAndStop(t *testing.T) {
	for _, via := range []string{"ctx", "stop"} {
		t.Run(via, func(t *testing.T) {
			conn := &lifecycleAMQPConn{}
			c := &Consumer{conn: conn}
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

			want := 1
			if via == "ctx" {
				want = 0 // Run does not clean up; Stop owns teardown
			}
			if conn.closeCount() != want {
				t.Fatalf("connection closed %d times, want %d", conn.closeCount(), want)
			}
			if err := c.Stop(context.Background()); err != nil {
				t.Fatalf("second Stop: %v", err)
			}
			if conn.closeCount() != 1 {
				t.Fatalf("connection closed %d times after second Stop, want 1", conn.closeCount())
			}
		})
	}
}
