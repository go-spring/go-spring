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
	"errors"
	"sync"
	"testing"
	"time"

	rocketmq "github.com/apache/rocketmq-client-go/v2"
	"github.com/apache/rocketmq-client-go/v2/consumer"
	"github.com/apache/rocketmq-client-go/v2/primitive"
	"go-spring.org/cloud/governance/capability/ratelimit"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/cloud/governance/dataplane/inbound/admission"
	serverfault "go-spring.org/cloud/governance/dataplane/inbound/fault"
	inboundobserve "go-spring.org/cloud/governance/dataplane/inbound/observe"
	"go-spring.org/cloud/messaging"
	"go-spring.org/cloud/traffic"
)

// TestConsumeResultOf pins the consume outcome mapping: success acks; a
// handler failure asks for redelivery and carries its error; a governance
// refusal asks for redelivery WITHOUT reporting an error, so a busy instance is
// not mistaken for a poisoned message.
func TestConsumeResultOf(t *testing.T) {
	if got, err := consumeResultOf(nil); got != consumer.ConsumeSuccess || err != nil {
		t.Fatalf("nil => (%v, %v), want (ConsumeSuccess, nil)", got, err)
	}
	boom := errors.New("boom")
	if got, err := consumeResultOf(boom); got != consumer.ConsumeRetryLater || !errors.Is(err, boom) {
		t.Fatalf("handler error => (%v, %v), want (ConsumeRetryLater, boom)", got, err)
	}

	// A real refusal: hold the bulkhead's only slot, then admit a second request.
	factories, err := ratelimit.NewFactory([]ratelimit.Provider{ratelimit.NewLocalProvider()})
	if err != nil {
		t.Fatal(err)
	}
	m, err := admission.NewManager(factories)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if err := m.Apply(admission.Settings{Rules: []admission.Rule{{
		Service: "rocketmq:svc",
		Policy:  admission.Policy{MaxConcurrent: 1},
	}}}); err != nil {
		t.Fatal(err)
	}
	inb, err := inbound.Over("rocketmq", "rocketmq:svc", m, nil, serverfault.NewManager())
	if err != nil {
		t.Fatal(err)
	}
	op := inboundobserve.MessagingServerOp(context.Background(),
		traffic.NewDefaultPropagator(traffic.DefaultBinding()), "rocketmq", "process", "t")

	started := make(chan struct{})
	release := make(chan struct{})
	go func() {
		_ = inb.Run(context.Background(), op, func(context.Context) error {
			close(started)
			<-release
			return nil
		})
	}()
	<-started
	rerr := inb.Run(context.Background(), op, func(context.Context) error { return nil })
	close(release)

	var ref *inbound.Refusal
	if !errors.As(rerr, &ref) {
		t.Fatalf("second request must be refused, got %v", rerr)
	}
	if got, cerr := consumeResultOf(rerr); got != consumer.ConsumeRetryLater || cerr != nil {
		t.Fatalf("refusal => (%v, %v), want (ConsumeRetryLater, nil)", got, cerr)
	}
}

// capturePushConsumer captures the subscription callback so the test can drive
// one delivery and observe the handler's context.
type capturePushConsumer struct {
	rocketmq.PushConsumer
	cb      func(context.Context, ...*primitive.MessageExt) (consumer.ConsumeResult, error)
	started chan struct{}

	mu        sync.Mutex
	shutdowns int
}

func (f *capturePushConsumer) Subscribe(_ string, _ consumer.MessageSelector,
	cb func(context.Context, ...*primitive.MessageExt) (consumer.ConsumeResult, error)) error {
	f.cb = cb
	return nil
}

func (f *capturePushConsumer) Start() error {
	close(f.started)
	return nil
}

func (f *capturePushConsumer) Shutdown() error {
	f.mu.Lock()
	f.shutdowns++
	f.mu.Unlock()
	return nil
}

func (f *capturePushConsumer) shutdownCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.shutdowns
}

// TestHandlerContextDerivesFromConsumerLoop pins that a delivered message's
// handler context descends from the consumer loop context, not the SDK
// callback's ctx: cancelling Run cancels the handler context.
func TestHandlerContextDerivesFromConsumerLoop(t *testing.T) {
	factories, err := ratelimit.NewFactory([]ratelimit.Provider{ratelimit.NewLocalProvider()})
	if err != nil {
		t.Fatal(err)
	}
	m, err := admission.NewManager(factories)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	inb, err := inbound.Over("rocketmq", "rocketmq:svc", m, nil, serverfault.NewManager())
	if err != nil {
		t.Fatal(err)
	}

	pc := &capturePushConsumer{started: make(chan struct{})}
	handlerCtx := make(chan context.Context, 1)
	c := &Consumer{
		pc:     pc,
		topics: []string{"t-test"},
		prop:   traffic.NewDefaultPropagator(traffic.DefaultBinding()),
		inb:    inb,
		handler: messaging.HandlerFunc(func(ctx context.Context, _ string, _ *messaging.Message) error {
			handlerCtx <- ctx
			return nil
		}),
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- c.Run(ctx, readyNow()) }()
	select {
	case <-pc.started:
	case <-time.After(2 * time.Second):
		t.Fatal("consumer did not start")
	}

	// The SDK passes its own ctx; the handler must still inherit loopCtx.
	go func() { _, _ = pc.cb(context.Background(), &primitive.MessageExt{}) }()
	var hctx context.Context
	select {
	case hctx = <-handlerCtx:
	case <-time.After(2 * time.Second):
		t.Fatal("handler not called")
	}

	cancel()
	select {
	case <-hctx.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("handler context was not cancelled with the consumer loop")
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Run did not return")
	}
}
