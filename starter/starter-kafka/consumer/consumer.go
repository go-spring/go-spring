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

// consumer.go is the inbound entity: one gs.Server per
// ${spring.messaging.consumer.<name>} entry, over its own franz-go client. Like
// an HTTP server it owns a long-running loop and dispatches every delivered
// message to the application's single [messaging.Handler], tagged with the
// topic it came from. Group and topics are fixed at client construction — a
// franz-go reality — and every topic in the instance shares that one group.
//
// Delivery happens on the poll loop synchronously: a successful handling marks
// the record for commit, but only while no earlier record of its partition has
// failed — a later mark would move the commit point straight past the failure.
// A governance refusal holds and retries the same record in place; a handler
// failure leaves the record and every later record of its partition unmarked,
// so they are redelivered on the next rebalance/restart. Bounding a poison
// record (retry / dead-letter) is the handler's job — see [messaging.Retry] /
// [messaging.DeadLetter].

package StarterKafkaConsumer

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
	"go-spring.org/cloud/governance/dataplane/inbound"
	inboundobserve "go-spring.org/cloud/governance/dataplane/inbound/observe"
	"go-spring.org/cloud/messaging"
	"go-spring.org/cloud/traffic"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	"go-spring.org/starter-kafka/common"
	"go-spring.org/stdlib/timeutil"
	"go.opentelemetry.io/otel"
)

// topicPartition identifies one partition in the commit tracker.
type topicPartition struct {
	topic     string
	partition int32
}

// Consumer is the inbound server bean: it polls its franz-go client and
// delivers each record through the inbound handle.
type Consumer struct {
	// kafka is the underlying franz-go client, reached only inside this
	// package: the poll loop and the commit marking.
	kafka *kgo.Client

	// prop is the process traffic convention, used to extract the upstream
	// trace and the load-test marker from each record.
	prop traffic.Propagator

	// inb is the INBOUND governance handle every consumed record runs through:
	// observe → admission (rate limit / bulkhead / fault) → handler. A record is
	// a server request, so it uses the inbound model rather than the outbound
	// chain. It shares the connection's service label with the produce chain.
	inb *inbound.Inbound

	topics  []string
	group   string
	handler messaging.Handler

	// blocked holds, per topic-partition, the offset of the first record whose
	// handling failed. The poll loop marks only the contiguous-success prefix,
	// so records above this offset are handled but not marked: MarkCommitRecords
	// moves the commit point straight to offset+1 without checking for gaps,
	// which would silently skip the failed record. Touched only by the poll
	// loop goroutine.
	blocked map[topicPartition]int64

	mu   sync.Mutex
	stop sync.Once

	cancel context.CancelFunc
}

// NewConsumer assembles one inbound instance: the raw consumer client (via the
// optional Driver bean; group + topics fixed here), its inbound handle, and the
// single handler the framework injects by type.
func NewConsumer(ctx context.Context, name string, c ConsumerConfig, d Driver, handler messaging.Handler, runtime *inbound.Runtime, mw messaging.Middleware) (*Consumer, error) {
	raw, err := d.CreateConsumerClient(ctx, name, c, runtime)
	if err != nil {
		return nil, err
	}
	// The driver only constructs; the startup probe belongs to this bean's
	// construction path, after the client is complete.
	if err := common.Probe(ctx, raw, c.ConnConfig); err != nil {
		return nil, err
	}
	inb, err := runtime.InboundFor("kafka", common.ServiceLabel(c.Brokers))
	if err != nil {
		raw.Close()
		return nil, err
	}
	log.Info(ctx, log.TagAppDef, "create kafka consumer success", log.String("name", name), log.String("brokers", c.Brokers))
	return &Consumer{
		kafka:   raw,
		prop:    runtime.Traffic,
		inb:     inb,
		topics:  append([]string(nil), c.Topics...),
		group:   c.Group,
		handler: messaging.Recover(messaging.Wrap(handler, mw)),
	}, nil
}

// Run starts the delivery loop after the application signals readiness and
// blocks until ctx is cancelled or Stop is called. Run only starts the loop and
// blocks; teardown (closing the client exactly once) belongs to [Consumer.Stop].
// It implements [gs.Server].
func (c *Consumer) Run(ctx context.Context, sig gs.ReadySignal) error {
	loopCtx, cancel := context.WithCancel(ctx)
	c.mu.Lock()
	c.cancel = cancel
	c.mu.Unlock()
	defer cancel()

	<-sig.TriggerAndWait()
	if loopCtx.Err() != nil {
		return nil
	}
	log.Info(loopCtx, log.TagAppDef, "kafka consumer started",
		log.String("group", c.group), log.Strings("topics", c.topics))

	for loopCtx.Err() == nil {
		fetches := c.kafka.PollFetches(loopCtx)
		for _, e := range fetches.Errors() {
			if e.Err != context.Canceled && e.Err != context.DeadlineExceeded {
				log.Error(loopCtx, log.TagAppDef, e.Err, "kafka consumer poll failed", log.String("topic", e.Topic))
			}
		}
		fetches.EachRecord(func(rec *kgo.Record) {
			if loopCtx.Err() != nil {
				return
			}
			msgCtx := otel.GetTextMapPropagator().Extract(loopCtx, common.NewRecordCarrier(rec))
			// Extract the load-test marker the producer put in a record header.
			msgCtx = c.prop.Extract(msgCtx, common.NewRecordCarrier(rec))
			if err := c.deliver(loopCtx, msgCtx, rec); err != nil {
				log.Error(msgCtx, log.TagAppDef, err, "kafka consumer handler failed", log.String("topic", rec.Topic))
			}
		})
	}
	return nil
}

// deliver runs one record and decides its commit outcome. A successful
// handling marks the record for commit only when its partition has no earlier
// unhandled record (see [Consumer.shouldMark]); a governance refusal holds and
// retries the same record in place; a handler failure blocks the partition at
// this offset, so neither it nor any later record of the partition is marked.
// The client is configured with AutoCommitMarks, so the commit point only moves
// past marked records: the failed record and the records handled after it on
// the same partition are all redelivered on the next rebalance/restart.
func (c *Consumer) deliver(loopCtx context.Context, msgCtx context.Context, rec *kgo.Record) error {
	for {
		err := inbound.Chain(
			func(attemptCtx context.Context) error {
				return c.handler.Handle(attemptCtx, rec.Topic, common.FromRecord(rec))
			},
			c.inboundMiddleware(rec),
		)(msgCtx)
		if err == nil {
			if c.shouldMark(rec) {
				c.kafka.MarkCommitRecords(rec)
			}
			return nil
		}
		var ref *inbound.Refusal
		if errors.As(err, &ref) && loopCtx.Err() == nil {
			// Governance refused this attempt: hold and retry rather than
			// committing the record. The sleep also applies backpressure to the
			// poll loop.
			if !timeutil.Sleep(loopCtx, refusalDelay(ref)) {
				return loopCtx.Err()
			}
			continue
		}
		// A handler failure must not advance the offset: the record stays
		// uncommitted and is redelivered. Bounding a poison record is the
		// handler's job (messaging.Retry / messaging.DeadLetter), not the
		// driver's — silently dropping it would make the same handler behave
		// differently here than on every other broker.
		c.noteFailure(rec)
		return err
	}
}

// shouldMark reports whether rec may be marked for commit. A partition with a
// failed record is blocked at that offset: records below it still belong to the
// contiguous prefix and are marked; the record at it is the failed one on
// redelivery, so marking resumes with it; records above it are handled but not
// marked, because MarkCommitRecords moves the commit point straight to
// offset+1 and would commit past the failure. A block is stale when the
// committed offset has already moved past it — only possible after the
// partition was reassigned and another member handled the gap — and is dropped
// too.
func (c *Consumer) shouldMark(rec *kgo.Record) bool {
	key := topicPartition{topic: rec.Topic, partition: rec.Partition}
	at, blocked := c.blocked[key]
	if !blocked {
		return true
	}
	if rec.Offset > at && !c.committedPast(rec.Topic, rec.Partition, at) {
		return false
	}
	if rec.Offset >= at {
		delete(c.blocked, key)
	}
	return true
}

// noteFailure remembers the earliest failed offset of the record's partition.
func (c *Consumer) noteFailure(rec *kgo.Record) {
	key := topicPartition{topic: rec.Topic, partition: rec.Partition}
	if at, ok := c.blocked[key]; ok && at <= rec.Offset {
		return
	}
	if c.blocked == nil {
		c.blocked = make(map[topicPartition]int64)
	}
	c.blocked[key] = rec.Offset
}

// committedPast reports whether the committed offset of the partition is
// already past at. This consumer never marks past its block, so it is only true
// after the partition moved to another member and came back.
func (c *Consumer) committedPast(topic string, partition int32, at int64) bool {
	partitions, ok := c.kafka.CommittedOffsets()[topic]
	if !ok {
		return false
	}
	eo, ok := partitions[partition]
	return ok && eo.Offset > at
}

// Ping reports whether the broker is reachable, through the underlying client.
// It is the capability a health indicator probes: a consumer-only application
// exports its own Indicator over this, instead of importing the producer
// starter just for a probe. Like the publisher's, it is a cluster-level check,
// not a delivery signal.
func (c *Consumer) Ping(ctx context.Context) error { return c.kafka.Ping(ctx) }

// Stop cancels the poll loop and closes the client. It is idempotent: repeated
// calls after the first cleanup only return. It implements [gs.Server].
func (c *Consumer) Stop(context.Context) error {
	c.close()
	return nil
}

// close runs the Stop cleanup: cancel the loop context, then close the
// client. Run only starts and blocks; teardown belongs to Stop.
func (c *Consumer) close() {
	c.stop.Do(func() {
		c.mu.Lock()
		cancel := c.cancel
		c.mu.Unlock()
		cancel()
		c.kafka.Close()
	})
}

// Refusal-retry waits, mirroring the other messaging starters: the caller's
// asked-for wait when known, otherwise a short default, always bounded.
const (
	defaultRefusalDelay = 500 * time.Millisecond
	maxRefusalDelay     = 5 * time.Second
)

func refusalDelay(ref *inbound.Refusal) time.Duration {
	d := ref.RetryAfter()
	if d <= 0 {
		d = defaultRefusalDelay
	}
	if d > maxRefusalDelay {
		d = maxRefusalDelay
	}
	return d
}

// inboundMiddleware runs one delivery through the consumer's inbound handle:
// observe → admission → next. It is the single layer in the consume chain.
func (c *Consumer) inboundMiddleware(rec *kgo.Record) inbound.Middleware {
	return func(next inbound.Handler) inbound.Handler {
		return func(ctx context.Context) error {
			// A delivery is the handling of one record: the consumer edge.
			op := inboundobserve.MessagingServerOp(ctx, c.prop, common.System, "process", rec.Topic)
			op.Observe.Log.Tag = common.AccessTag
			return c.inb.Run(ctx, op, next)
		}
	}
}
