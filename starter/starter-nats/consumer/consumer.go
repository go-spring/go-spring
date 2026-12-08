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

	"github.com/nats-io/nats.go"
	"go-spring.org/cloud/governance"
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

// Consumer is the inbound server bean: it subscribes every configured topic
// and delivers each message to the application handler through the inbound
// observation chain.
type Consumer struct {
	// raw is the underlying NATS connection, held privately: it is the
	// subscription carrier and the drain target.
	raw *nats.Conn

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
	stopCh   chan struct{}
	stopOnce sync.Once
	stopErr  error
}

// newConsumer dials one inbound connection via the optional Driver bean and
// applies the opt-in startup connectivity check.
func newConsumer(ctx *gs.ContextProvider, name string, c ConsumerConfig, d Driver,
	handler messaging.Handler, runtime *governance.Runtime, mw messaging.Middleware) (*Consumer, error) {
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
		stopCh:  make(chan struct{}),
	}, nil
}

// Run subscribes every topic after the application signals readiness and blocks
// until Stop. It implements [gs.Server].
func (c *Consumer) Run(ctx context.Context, sig gs.ReadySignal) error {
	<-sig.TriggerAndWait()

	for _, topic := range c.topics {
		observe := c.inboundMiddleware(topic)
		sub, err := c.raw.QueueSubscribe(topic, c.group, func(nm *nats.Msg) {
			deliver := inbound.Chain(
				func(msgCtx context.Context) error {
					return c.handler.Handle(msgCtx, topic, common.FromNatsMsg(nm))
				},
				c.traceMiddleware(nm),
				observe,
			)
			if herr := deliver(context.Background()); herr != nil {
				var ref *inbound.Refusal
				if errors.As(herr, &ref) {
					// A governance refusal is not a handler failure. Core NATS
					// has no application-level nack, so the message is dropped;
					// say so rather than reporting a handler bug.
					log.Warn(context.Background(), log.TagAppDef,
						"nats consume refused by governance, message dropped",
						log.String("topic", topic), log.String("verdict", ref.Verdict().String()))
					return
				}
				log.Error(context.Background(), log.TagAppDef, herr,
					"nats consumer handler failed", log.String("topic", topic))
			}
		})
		if err != nil {
			return errutil.Explain(err, "nats: subscribe %q", topic)
		}
		c.mu.Lock()
		c.subs = append(c.subs, sub)
		c.mu.Unlock()
	}
	log.Info(ctx, log.TagAppDef, "nats consumer started", log.String("group", c.group), log.Strings("topics", c.topics))

	select {
	case <-ctx.Done():
		return nil
	case <-c.stopCh:
		return nil
	}
}

// Ping reports whether the broker is reachable, through the underlying
// connection. It is the capability the instance's health indicator probes.
func (c *Consumer) Ping(ctx context.Context) error { return common.Ping(ctx, c.raw) }

// Stop unsubscribes every topic and drains the connection. It implements
// [gs.Server].
func (c *Consumer) Stop(context.Context) error {
	c.stopOnce.Do(func() {
		close(c.stopCh)
		c.mu.Lock()
		subs := c.subs
		c.mu.Unlock()
		for _, sub := range subs {
			_ = sub.Unsubscribe()
		}
		c.stopErr = c.raw.Drain()
	})
	return c.stopErr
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
