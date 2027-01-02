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
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/apache/pulsar-client-go/pulsar"
	"go-spring.org/cloud/governance/capability/ratelimit"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/cloud/governance/dataplane/inbound/admission"
	serverfault "go-spring.org/cloud/governance/dataplane/inbound/fault"
	"go-spring.org/cloud/messaging"
	"go-spring.org/cloud/traffic"
	"go-spring.org/stdlib/testing/assert"
)

// fakeMessage is a pulsar.Message that only implements what the driver's
// consume loop touches (topic, properties, payload); everything else panics
// via the nil embedded interface if reached unexpectedly.
type fakeMessage struct {
	pulsar.Message
}

func (fakeMessage) Topic() string                 { return "t-test" }
func (fakeMessage) Properties() map[string]string { return nil }
func (fakeMessage) Key() string                   { return "k-1" }
func (fakeMessage) Payload() []byte               { return []byte("hello") }
func (fakeMessage) PublishTime() time.Time        { return time.Unix(0, 0) }

// fakeConsumer delivers exactly one message, then mirrors context
// cancellation the way a real consumer does when Close cancels the loop.
type fakeConsumer struct {
	pulsar.Consumer

	mu        sync.Mutex
	delivered bool
	ackCalls  int
	ackErr    error // returned by Ack; exercises the warn path when non-nil
}

func (f *fakeConsumer) Receive(ctx context.Context) (pulsar.Message, error) {
	f.mu.Lock()
	first := !f.delivered
	f.delivered = true
	f.mu.Unlock()
	if first {
		return fakeMessage{}, nil
	}
	<-ctx.Done()
	return nil, ctx.Err()
}

func (f *fakeConsumer) Ack(pulsar.Message) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ackCalls++
	return f.ackErr
}

func (f *fakeConsumer) Nack(pulsar.Message) {}
func (f *fakeConsumer) Close()              {}

// TestReceiveLoopAckErrorCoversWarnPath drives one topic's receive loop
// against a fake consumer whose Ack fails, proving the loop still calls Ack,
// logs the failure instead of panicking, and stops when the loop is cancelled.
func TestReceiveLoopAckErrorCoversWarnPath(t *testing.T) {
	factories, err := ratelimit.NewFactory([]ratelimit.Provider{ratelimit.NewLocalProvider()})
	if err != nil {
		t.Fatal(err)
	}
	m, err := admission.NewManager(factories)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = m.Close() }()
	inb, err := inbound.Over("pulsar", "pulsar:svc", m, nil, serverfault.NewManager())
	if err != nil {
		t.Fatal(err)
	}

	fc := &fakeConsumer{ackErr: errors.New("ack refused")}
	prop := traffic.NewDefaultPropagator(traffic.DefaultBinding())
	c := &Consumer{
		prop:    prop,
		inb:     inb,
		handler: messaging.Recover(messaging.HandlerFunc(func(_ context.Context, _ string, m *messaging.Message) error { return nil })),
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	c.wg.Add(1)
	go func() {
		defer close(done)
		c.receiveLoop(ctx, "t-test", fc)
	}()

	// Wait for the fake's single delivery to be acked, then cancel the loop.
	deadline := time.After(5 * time.Second)
	for {
		fc.mu.Lock()
		acks := fc.ackCalls
		fc.mu.Unlock()
		if acks >= 1 {
			break
		}
		select {
		case <-deadline:
			t.Fatal("handler was never invoked")
		case <-time.After(10 * time.Millisecond):
		}
	}
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("receive loop did not stop")
	}

	fc.mu.Lock()
	defer fc.mu.Unlock()
	assert.That(t, fc.ackCalls == 1).True()
}
