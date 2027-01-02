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

package StarterRocketMQConsumer

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/apache/rocketmq-client-go/v2"
	"github.com/apache/rocketmq-client-go/v2/consumer"
	"github.com/apache/rocketmq-client-go/v2/primitive"
	"go-spring.org/cloud/governance/capability/ratelimit"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/cloud/governance/dataplane/inbound/admission"
	serverfault "go-spring.org/cloud/governance/dataplane/inbound/fault"
	"go-spring.org/cloud/messaging"
	"go-spring.org/cloud/traffic"
	"go-spring.org/spring/gs"
)

// passthroughInbound is an inbound handle that admits everything.
func passthroughInbound(t *testing.T) *inbound.Inbound {
	t.Helper()
	factories, err := ratelimit.NewFactory([]ratelimit.Provider{ratelimit.NewLocalProvider()})
	if err != nil {
		t.Fatal(err)
	}
	m, err := admission.NewManager(factories)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Close() })
	inb, err := inbound.Over("rocketmq", "rocketmq:svc", m, nil, serverfault.NewManager())
	if err != nil {
		t.Fatal(err)
	}
	return inb
}

type readySignal chan struct{}

func (r readySignal) TriggerAndWait() <-chan struct{} { return r }

func readyNow() gs.ReadySignal {
	ch := make(chan struct{})
	close(ch)
	return readySignal(ch)
}

type lifecyclePushConsumer struct {
	rocketmq.PushConsumer

	mu         sync.Mutex
	subscribes int
	starts     int
	shutdowns  int
	started    chan struct{}
}

func (f *lifecyclePushConsumer) Subscribe(string, consumer.MessageSelector,
	func(context.Context, ...*primitive.MessageExt) (consumer.ConsumeResult, error)) error {
	f.mu.Lock()
	f.subscribes++
	f.mu.Unlock()
	return nil
}

func (f *lifecyclePushConsumer) Start() error {
	f.mu.Lock()
	f.starts++
	f.mu.Unlock()
	close(f.started)
	return nil
}

func (f *lifecyclePushConsumer) Shutdown() error {
	f.mu.Lock()
	f.shutdowns++
	f.mu.Unlock()
	return nil
}

func (f *lifecyclePushConsumer) shutdownCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.shutdowns
}

func TestRunStopsOnContextCancelAndStop(t *testing.T) {
	for _, via := range []string{"ctx", "stop"} {
		t.Run(via, func(t *testing.T) {
			pc := &lifecyclePushConsumer{started: make(chan struct{})}
			c := &Consumer{pc: pc, topics: []string{"t-test"}}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			done := make(chan error, 1)
			go func() { done <- c.Run(ctx, readyNow()) }()
			select {
			case <-pc.started:
			case <-time.After(2 * time.Second):
				t.Fatal("consumer did not start")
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
			if pc.shutdownCount() != want {
				t.Fatalf("push consumer shut down %d times, want %d", pc.shutdownCount(), want)
			}
			if err := c.Stop(context.Background()); err != nil {
				t.Fatalf("second Stop: %v", err)
			}
			if pc.shutdownCount() != 1 {
				t.Fatalf("push consumer shut down %d times after second Stop, want 1", pc.shutdownCount())
			}
		})
	}
}

// TestStopWaitsForInFlightHandler pins that Stop returns only after a batch
// the SDK callback is still handling has finished: the push consumer is shut
// down first, so no further batch arrives, then the handler in flight is
// waited for.
func TestStopWaitsForInFlightHandler(t *testing.T) {
	pc := &capturePushConsumer{started: make(chan struct{})}
	entered := make(chan struct{})
	release := make(chan struct{})
	c := &Consumer{
		pc:     pc,
		topics: []string{"t-test"},
		prop:   traffic.NewDefaultPropagator(traffic.DefaultBinding()),
		inb:    passthroughInbound(t),
		handler: messaging.HandlerFunc(func(context.Context, string, *messaging.Message) error {
			select {
			case <-entered:
			default:
				close(entered)
			}
			<-release
			return nil
		}),
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	runDone := make(chan error, 1)
	go func() { runDone <- c.Run(ctx, readyNow()) }()
	select {
	case <-pc.started:
	case <-time.After(2 * time.Second):
		t.Fatal("consumer did not start")
	}

	// The SDK hands a batch to the callback on one of its own goroutines.
	batchDone := make(chan consumer.ConsumeResult, 1)
	go func() { res, _ := pc.cb(context.Background(), &primitive.MessageExt{}); batchDone <- res }()
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("handler not called")
	}

	stopDone := make(chan error, 1)
	go func() { stopDone <- c.Stop(context.Background()) }()
	select {
	case err := <-stopDone:
		t.Fatalf("Stop returned (%v) while a handler was still running", err)
	case <-time.After(100 * time.Millisecond):
	}
	if got := pc.shutdownCount(); got != 1 {
		t.Fatalf("push consumer shut down %d times before the wait, want 1", got)
	}

	close(release)
	select {
	case err := <-stopDone:
		if err != nil {
			t.Fatalf("Stop: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Stop did not return after the handler finished")
	}
	if res := <-batchDone; res != consumer.ConsumeSuccess {
		t.Fatalf("in-flight batch result %v, want ConsumeSuccess", res)
	}

	// A batch the SDK still delivers after Stop is handed back unhandled.
	if res, _ := pc.cb(context.Background(), &primitive.MessageExt{}); res != consumer.ConsumeRetryLater {
		t.Fatalf("late batch result %v, want ConsumeRetryLater", res)
	}
}
