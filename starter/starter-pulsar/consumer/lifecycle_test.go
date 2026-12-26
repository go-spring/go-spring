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

package StarterPulsarConsumer

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/apache/pulsar-client-go/pulsar"
	"go-spring.org/cloud/messaging"
	"go-spring.org/cloud/traffic"
	"go-spring.org/spring/gs"
)

type readySignal chan struct{}

func (r readySignal) TriggerAndWait() <-chan struct{} { return r }

func readyNow() gs.ReadySignal {
	ch := make(chan struct{})
	close(ch)
	return readySignal(ch)
}

type lifecyclePulsarConsumer struct {
	pulsar.Consumer

	mu     sync.Mutex
	closes int
}

func (f *lifecyclePulsarConsumer) Receive(ctx context.Context) (pulsar.Message, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}

func (f *lifecyclePulsarConsumer) Close() {
	f.mu.Lock()
	f.closes++
	f.mu.Unlock()
}

func (f *lifecyclePulsarConsumer) closeCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.closes
}

type lifecyclePulsarClient struct {
	pulsar.Client

	mu         sync.Mutex
	consumer   pulsar.Consumer
	subscribes int
	closes     int
	subscribed chan struct{}
}

func (f *lifecyclePulsarClient) Subscribe(pulsar.ConsumerOptions) (pulsar.Consumer, error) {
	f.mu.Lock()
	f.subscribes++
	f.mu.Unlock()
	close(f.subscribed)
	return f.consumer, nil
}

func (f *lifecyclePulsarClient) Close() {
	f.mu.Lock()
	f.closes++
	f.mu.Unlock()
}

func (f *lifecyclePulsarClient) closeCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.closes
}

func TestRunStopsOnContextCancelAndStop(t *testing.T) {
	for _, via := range []string{"ctx", "stop"} {
		t.Run(via, func(t *testing.T) {
			pc := &lifecyclePulsarConsumer{}
			client := &lifecyclePulsarClient{consumer: pc, subscribed: make(chan struct{})}
			c := &Consumer{
				cl:      client,
				topics:  []string{"t-test"},
				group:   "g",
				prop:    traffic.NewDefaultPropagator(traffic.DefaultBinding()),
				handler: messaging.Recover(messaging.HandlerFunc(func(context.Context, string, *messaging.Message) error { return nil })),
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			done := make(chan error, 1)
			go func() { done <- c.Run(ctx, readyNow()) }()
			select {
			case <-client.subscribed:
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
			if client.closeCount() != want || pc.closeCount() != want {
				t.Fatalf("closes: client=%d consumer=%d, want %d each", client.closeCount(), pc.closeCount(), want)
			}
			if err := c.Stop(context.Background()); err != nil {
				t.Fatalf("second Stop: %v", err)
			}
			if client.closeCount() != 1 || pc.closeCount() != 1 {
				t.Fatalf("closes after second Stop: client=%d consumer=%d, want 1 each", client.closeCount(), pc.closeCount())
			}
		})
	}
}
