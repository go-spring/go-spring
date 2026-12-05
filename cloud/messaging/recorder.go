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

package messaging

import (
	"context"
	"errors"
	"maps"
	"slices"
	"sync"
)

// Recorder is the in-memory [Publisher] this package ships for tests: it
// records every publish, per topic and in publish order, and delivers nothing.
//
// It claims only what the seam it implements promises. Publisher is the
// outbound side — "hand this message to the broker" — so recording is a
// faithful stand-in for a caller that wants to observe what would go on the
// wire. It is NOT a broker: delivery, redelivery and acknowledgement are the
// consumer side's broker-specific semantics and have no representation here. A
// test that needs a [Handler] to see a message calls the handler directly; one
// that needs real broker behavior belongs to an example smoke run.
//
// The zero value is not usable; construct with [NewRecorder]. A Recorder is
// safe for concurrent use.
type Recorder struct {
	mu      sync.Mutex
	topics  []string              // one entry per publish, in order
	byTopic map[string][]*Message // topic -> recorded messages
	err     error                 // non-nil makes Publish fail
	closed  bool
}

// NewRecorder returns an empty recorder.
func NewRecorder() *Recorder {
	return &Recorder{byTopic: make(map[string][]*Message)}
}

// Publish records msg under topic and returns nil. After [Recorder.Fail] sets
// an error it returns that error and records nothing — the shape a driver
// failure takes, so retry and dead-letter wrappers are exercised. Publishing
// after Close returns an error.
func (r *Recorder) Publish(_ context.Context, topic string, msg *Message) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return errors.New("messaging: publish on a closed recorder")
	}
	if r.err != nil {
		return r.err
	}
	r.topics = append(r.topics, topic)
	r.byTopic[topic] = append(r.byTopic[topic], cloneMessage(msg))
	return nil
}

// Close marks the recorder closed; later publishes fail. It releases nothing.
func (r *Recorder) Close() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.closed = true
	return nil
}

// Fail makes every subsequent publish return err, recording nothing.
// Fail(nil) clears the failure.
func (r *Recorder) Fail(err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.err = err
}

// Topics returns the topic of every publish, in publish order.
func (r *Recorder) Topics() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.topics)
}

// Messages returns the messages recorded for topic, in publish order. The slice
// and its messages are copies: mutating them does not change the record.
func (r *Recorder) Messages(topic string) []*Message {
	r.mu.Lock()
	defer r.mu.Unlock()
	msgs := r.byTopic[topic]
	out := make([]*Message, len(msgs))
	for i, m := range msgs {
		out[i] = cloneMessage(m)
	}
	return out
}

// cloneMessage copies the fields a caller may mutate after publishing, so the
// record stays what was true at publish time.
func cloneMessage(m *Message) *Message {
	if m == nil {
		return nil
	}
	c := *m
	c.Payload = slices.Clone(m.Payload)
	c.Headers = maps.Clone(m.Headers)
	return &c
}
