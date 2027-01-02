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

package StarterMQTTConsumer

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/eclipse/paho.golang/paho"
	"go-spring.org/spring/gs"
)

type readySignal chan struct{}

func (r readySignal) TriggerAndWait() <-chan struct{} { return r }

// connWith builds the connection half over m the way the driver does.
func connWith(m mqttManager) *ConsumerConn {
	c := newConsumerConn(context.Background())
	c.setConn(m)
	return c
}

func readyNow() gs.ReadySignal {
	ch := make(chan struct{})
	close(ch)
	return readySignal(ch)
}

type lifecycleManager struct {
	mu           sync.Mutex
	subscribes   int
	unsubscribes int
	disconnects  int
	subscribed   chan struct{}
}

func (f *lifecycleManager) AwaitConnection(context.Context) error { return nil }

func (f *lifecycleManager) Subscribe(context.Context, *paho.Subscribe) (*paho.Suback, error) {
	f.mu.Lock()
	f.subscribes++
	f.mu.Unlock()
	close(f.subscribed)
	return &paho.Suback{}, nil
}

func (f *lifecycleManager) Unsubscribe(context.Context, *paho.Unsubscribe) (*paho.Unsuback, error) {
	f.mu.Lock()
	f.unsubscribes++
	f.mu.Unlock()
	return &paho.Unsuback{}, nil
}

func (f *lifecycleManager) Disconnect(context.Context) error {
	f.mu.Lock()
	f.disconnects++
	f.mu.Unlock()
	return nil
}

func (f *lifecycleManager) disconnectCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.disconnects
}

func TestRunStopsOnContextCancelAndStop(t *testing.T) {
	for _, via := range []string{"ctx", "stop"} {
		t.Run(via, func(t *testing.T) {
			m := &lifecycleManager{subscribed: make(chan struct{})}
			c := &Consumer{
				ConsumerConn: connWith(m),
				topics:       []string{"sensors/temp"},
				group:        "workers",
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			done := make(chan error, 1)
			go func() { done <- c.Run(ctx, readyNow()) }()
			select {
			case <-m.subscribed:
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
			if m.disconnectCount() != want {
				t.Fatalf("connection disconnected %d times, want %d", m.disconnectCount(), want)
			}
			if err := c.Stop(context.Background()); err != nil {
				t.Fatalf("second Stop: %v", err)
			}
			if m.disconnectCount() != 1 {
				t.Fatalf("connection disconnected %d times after second Stop, want 1", m.disconnectCount())
			}
		})
	}
}
