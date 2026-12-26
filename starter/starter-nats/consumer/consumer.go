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
// ${spring.messaging.consumer.<name>} entry, over its own NATS connection. It
// subscribes every configured topic (joining the queue group when set) and
// delivers each message to the single application handler, tagged with the
// subject it came from.

package StarterNATSConsumer

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/nats-io/nats.go"
	"go-spring.org/cloud/governance/dataplane/inbound"
	inboundobserve "go-spring.org/cloud/governance/dataplane/inbound/observe"
	"go-spring.org/cloud/messaging"
	"go-spring.org/cloud/propagate"
	"go-spring.org/cloud/traffic"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	"go-spring.org/starter-nats/common"
	"go-spring.org/stdlib/errutil"
)

// natsConn is the slice of *nats.Conn the consumer uses: subscriptions, the
// drain at shutdown, and the health probe.
type natsConn interface {
	QueueSubscribe(subj, queue string, cb nats.MsgHandler) (*nats.Subscription, error)
	Drain() error
	FlushTimeout(ttl time.Duration) error
}

// Consumer is the inbound server bean: it subscribes every configured topic
// and delivers each message to the application handler through the inbound
// observation chain.
type Consumer struct {
	// raw is the underlying NATS connection, held privately: it is the
	// subscription carrier and the drain target.
	raw natsConn

	// prop is the process traffic convention, used to extract the upstream
	// trace and the load-test marker from each delivered message.
	prop traffic.Propagator

	// inb is the INBOUND governance handle every delivered message runs
	// through: observe → admission (rate limit / bulkhead / fault) → handler.
	inb *inbound.Inbound

	topics  []string
	group   string
	handler messaging.Handler

	mu       sync.Mutex
	subs     []*nats.Subscription
	cancel   context.CancelFunc
	stopOnce sync.Once
	stopErr  error
}

// newConsumer dials one inbound connection via the optional Driver bean and
// applies the opt-in startup connectivity check.
func newConsumer(ctx *gs.ContextProvider, name string, c ConsumerConfig, d Driver,
	handler messaging.Handler, runtime *inbound.Runtime, mw messaging.Middleware) (*Consumer, error) {
	raw, err := d.CreateConsumerConn(ctx.Context, name, c, runtime)
	if err != nil {
		return nil, err
	}
	if err := common.CheckStartupConnectivity(ctx.Context, name, raw, c.ConnConfig); err != nil {
		return nil, err
	}
	inb, err := runtime.InboundFor("nats", common.ServiceLabel(c.URL))
	if err != nil {
		raw.Close()
		return nil, err
	}
	return &Consumer{
		raw:     raw,
		prop:    runtime.Traffic,
		inb:     inb,
		topics:  append([]string(nil), c.Topics...),
		group:   c.Group,
		handler: messaging.Recover(messaging.Wrap(handler, mw)),
	}, nil
}

// Run subscribes every topic after the application signals readiness and blocks
// until ctx is cancelled or Stop is called. Run only starts the loops and blocks; teardown belongs to
// [Consumer.Stop]. It implements [gs.Server].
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

	for _, topic := range c.topics {
		if loopCtx.Err() != nil {
			return nil
		}
		observe := c.inboundMiddleware(topic)
		sub, err := c.raw.QueueSubscribe(topic, c.group, func(nm *nats.Msg) {
			deliver := inbound.Chain(
				func(msgCtx context.Context) error {
					return c.handler.Handle(msgCtx, topic, common.FromNatsMsg(nm))
				},
				c.traceMiddleware(nm),
				observe,
			)
			if herr := deliver(loopCtx); herr != nil {
				var ref *inbound.Refusal
				if errors.As(herr, &ref) {
					// A governance refusal is not a handler failure. Core NATS
					// has no application-level nack, so the message is dropped;
					// say so rather than reporting a handler bug.
					log.Warn(loopCtx, log.TagAppDef,
						"nats consume refused by governance, message dropped",
						log.String("topic", topic), log.String("verdict", ref.Verdict().String()))
					return
				}
				log.Error(loopCtx, log.TagAppDef, herr,
					"nats consumer handler failed", log.String("topic", topic))
			}
		})
		if err != nil {
			return errutil.Explain(err, "nats: subscribe %q", topic)
		}
		c.mu.Lock()
		if loopCtx.Err() != nil {
			c.mu.Unlock()
			_ = sub.Unsubscribe()
			return nil
		}
		c.subs = append(c.subs, sub)
		c.mu.Unlock()
	}
	log.Info(ctx, log.TagAppDef, "nats consumer started", log.String("group", c.group), log.Strings("topics", c.topics))

	<-loopCtx.Done()
	return nil
}

// Ping reports whether the broker is reachable, through the underlying
// connection. It is the capability the instance's health indicator probes.
func (c *Consumer) Ping(ctx context.Context) error {
	timeout := time.Second
	if deadline, ok := ctx.Deadline(); ok {
		timeout = time.Until(deadline)
		if timeout <= 0 {
			return ctx.Err()
		}
	}
	return c.raw.FlushTimeout(timeout)
}

// Stop unsubscribes every topic and drains the connection. It is idempotent:
// repeated calls after the first cleanup only return. It implements
// [gs.Server].
func (c *Consumer) Stop(context.Context) error {
	c.close()
	return c.stopErr
}

// close runs the Stop cleanup: cancel the wait, unsubscribe every topic and
// drain the connection. Run only starts and blocks; teardown belongs to Stop.
func (c *Consumer) close() {
	c.stopOnce.Do(func() {
		c.mu.Lock()
		cancel := c.cancel
		if cancel != nil {
			cancel()
		}
		subs := c.subs
		c.subs = nil
		c.mu.Unlock()
		for _, sub := range subs {
			_ = sub.Unsubscribe()
		}
		c.stopErr = c.raw.Drain()
	})
}

// --- The consume pipeline ---
//
// Delivery is a standard middleware chain over the NATS carrier: trace
// extraction and observation are func(handler) handler layers, composed
// outermost-first like messaging.Chain. It is separate from the publish head's
// innerConn chain because a delivery runs in the inverted order (extract first,
// then declare, then observe), while the publish chain declares first.

// traceMiddleware extracts the upstream W3C trace and the load-test marker from
// the message into the ctx the handler sees.
func (c *Consumer) traceMiddleware(nm *nats.Msg) inbound.Middleware {
	return func(next inbound.Handler) inbound.Handler {
		return func(ctx context.Context) error {
			ctx = common.ExtractW3C(ctx, nm)
			ctx = c.prop.Extract(ctx, propagate.Header(nm.Header))
			return next(ctx)
		}
	}
}

// inboundMiddleware runs one delivery through the consumer's inbound handle:
// observe → admission → next. It is the single layer in the consume chain; a
// standalone consumer (tests) has no handle and runs the terminal inline.
func (c *Consumer) inboundMiddleware(topic string) inbound.Middleware {
	return func(next inbound.Handler) inbound.Handler {
		return func(ctx context.Context) error {
			if c.inb == nil {
				return next(ctx)
			}
			// A delivery is the handling of one message: the consumer edge.
			op := inboundobserve.MessagingServerOp(ctx, c.prop, common.System, "process", topic)
			op.Observe.Log.Tag = common.AccessTag
			return c.inb.Run(ctx, op, next)
		}
	}
}
