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

package StarterKafkaConsumer

import (
	"context"
	"errors"
	"testing"

	"github.com/twmb/franz-go/pkg/kgo"
	"go-spring.org/cloud/governance/capability/ratelimit"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/cloud/governance/dataplane/inbound/admission"
	serverfault "go-spring.org/cloud/governance/dataplane/inbound/fault"
	"go-spring.org/cloud/messaging"
	"go-spring.org/cloud/traffic"
)

// TestInboundMiddlewareRunsHandler pins that a delivery runs through the
// consumer's inbound handle and reaches the handler.
func TestInboundMiddlewareRunsHandler(t *testing.T) {
	factories, err := ratelimit.NewFactory([]ratelimit.Provider{ratelimit.NewLocalProvider()})
	if err != nil {
		t.Fatal(err)
	}
	m, err := admission.NewManager(factories)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	inb, err := inbound.Over("kafka", "kafka:svc", m, nil, serverfault.NewManager())
	if err != nil {
		t.Fatal(err)
	}
	c := &Consumer{inb: inb, prop: traffic.NewDefaultPropagator(traffic.DefaultBinding())}
	ran := false
	err = inbound.Chain(func(context.Context) error {
		ran = true
		return nil
	}, c.inboundMiddleware(&kgo.Record{Topic: "t"}))(context.Background())
	if err != nil || !ran {
		t.Fatalf("consume: err=%v ran=%v", err, ran)
	}
}

// newCommitClient builds a lazy franz-go consumer (no broker contact) with the
// commit options the driver sets.
func newCommitClient(t *testing.T) *kgo.Client {
	t.Helper()
	cli, err := kgo.NewClient(
		kgo.SeedBrokers("127.0.0.1:1"),
		kgo.ConsumeTopics("t"),
		kgo.ConsumerGroup("g"),
		kgo.AutoCommitMarks(),
	)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cli.Close)
	return cli
}

// TestShouldMarkContiguousPrefix pins the contiguous-prefix commit rule: after
// a record fails, later records of the same partition are handled but not
// marked, so the commit point cannot jump over the failure; marking resumes
// when the failed offset itself is handled again.
func TestShouldMarkContiguousPrefix(t *testing.T) {
	rec := func(topic string, partition int32, offset int64) *kgo.Record {
		return &kgo.Record{Topic: topic, Partition: partition, Offset: offset}
	}
	c := &Consumer{kafka: newCommitClient(t)}

	if !c.shouldMark(rec("t", 0, 0)) {
		t.Fatal("not blocked: record must be markable")
	}
	c.noteFailure(rec("t", 0, 1))
	if c.shouldMark(rec("t", 0, 2)) {
		t.Fatal("record past the failure must not be marked")
	}
	if c.shouldMark(rec("t", 0, 3)) {
		t.Fatal("every later record of the blocked partition must stay unmarked")
	}
	if !c.shouldMark(rec("t", 1, 2)) {
		t.Fatal("another partition must stay markable")
	}
	if !c.shouldMark(rec("t", 0, 0)) {
		t.Fatal("record below the failure is still contiguous")
	}
	if at, ok := c.blocked[topicPartition{topic: "t", partition: 0}]; !ok || at != 1 {
		t.Fatalf("block = %d/%v, want 1/true", at, ok)
	}
	if !c.shouldMark(rec("t", 0, 1)) {
		t.Fatal("failed record on redelivery must be markable")
	}
	if !c.shouldMark(rec("t", 0, 2)) {
		t.Fatal("marking must resume once the failed record succeeds")
	}

	c.noteFailure(rec("t", 0, 5))
	c.noteFailure(rec("t", 0, 2))
	if at := c.blocked[topicPartition{topic: "t", partition: 0}]; at != 2 {
		t.Fatalf("block = %d, want the earliest failed offset 2", at)
	}
}

// TestDeliverFailureBlocksLaterRecords pins the wiring: a handler failure
// records the partition block, so a following success on the same partition is
// not marked for commit.
func TestDeliverFailureBlocksLaterRecords(t *testing.T) {
	factories, err := ratelimit.NewFactory([]ratelimit.Provider{ratelimit.NewLocalProvider()})
	if err != nil {
		t.Fatal(err)
	}
	m, err := admission.NewManager(factories)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	inb, err := inbound.Over("kafka", "kafka:svc", m, nil, serverfault.NewManager())
	if err != nil {
		t.Fatal(err)
	}
	c := &Consumer{
		kafka: newCommitClient(t),
		prop:  traffic.NewDefaultPropagator(traffic.DefaultBinding()),
		inb:   inb,
		handler: messaging.HandlerFunc(func(_ context.Context, _ string, msg *messaging.Message) error {
			if string(msg.Payload) == "bad" {
				return errors.New("boom")
			}
			return nil
		}),
	}
	ctx := context.Background()
	bad := &kgo.Record{Topic: "t", Partition: 0, Offset: 4, Value: []byte("bad")}
	if err := c.deliver(ctx, ctx, bad); err == nil {
		t.Fatal("handler failure must be returned")
	}
	good := &kgo.Record{Topic: "t", Partition: 0, Offset: 5, Value: []byte("good")}
	if err := c.deliver(ctx, ctx, good); err != nil {
		t.Fatalf("deliver good record: %v", err)
	}
	if at, ok := c.blocked[topicPartition{topic: "t", partition: 0}]; !ok || at != 4 {
		t.Fatalf("block = %d/%v, want 4/true", at, ok)
	}
}
