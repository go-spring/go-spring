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

package StarterNATSConsumer

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/nats-io/nats.go"
	"go-spring.org/spring/gs"
)

type readySignal chan struct{}

func (r readySignal) TriggerAndWait() <-chan struct{} { return r }

func readyNow() gs.ReadySignal {
	ch := make(chan struct{})
	close(ch)
	return readySignal(ch)
}

type lifecycleConn struct {
	mu         sync.Mutex
	drains     int
	subscribes int
	subscribed chan struct{}
}

func (f *lifecycleConn) QueueSubscribe(string, string, nats.MsgHandler) (*nats.Subscription, error) {
	f.mu.Lock()
	f.subscribes++
	f.mu.Unlock()
	close(f.subscribed)
	return &nats.Subscription{}, nil
}

func (f *lifecycleConn) Drain() error {
	f.mu.Lock()
	f.drains++
	f.mu.Unlock()
	return nil
}

func (f *lifecycleConn) FlushTimeout(time.Duration) error { return nil }

func (f *lifecycleConn) drainCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.drains
}

func TestRunStopsOnContextCancelAndStop(t *testing.T) {
	for _, via := range []string{"ctx", "stop"} {
		t.Run(via, func(t *testing.T) {
			conn := &lifecycleConn{subscribed: make(chan struct{})}
			c := &Consumer{raw: conn, topics: []string{"t-test"}}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			done := make(chan error, 1)
			go func() { done <- c.Run(ctx, readyNow()) }()
			select {
			case <-conn.subscribed:
			case <-time.After(2 * time.Second):
				t.Fatal("consumer did not subscribe")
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
			if conn.drainCount() != want {
				t.Fatalf("connection drained %d times, want %d", conn.drainCount(), want)
			}
			if err := c.Stop(context.Background()); err != nil {
				t.Fatalf("second Stop: %v", err)
			}
			if conn.drainCount() != 1 {
				t.Fatalf("connection drained %d times after second Stop, want 1", conn.drainCount())
			}
		})
	}
}
