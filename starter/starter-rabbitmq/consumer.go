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
// ${spring.messaging.consumer.<name>} entry, over its own AMQP connection. It
// consumes every configured queue on its own channel and delivers to the single
// application handler tagged with the queue it came from.

package StarterRabbitMQ

import (
	"context"
	"errors"
	"sync"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
	"go-spring.org/cloud/governance"
	"go-spring.org/cloud/governance/capability/label"
	"go-spring.org/cloud/governance/dataplane/inbound"
	inboundobserve "go-spring.org/cloud/governance/dataplane/inbound/observe"
	"go-spring.org/cloud/messaging"
	"go-spring.org/cloud/traffic"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/errutil"
)

// Consumer is the inbound server bean. [Consumer.Conn] is the raw connection the
// subscriptions and Channel calls bottom out in.
type Consumer struct {
	// Conn is the raw AMQP connection, held for the channels and the shutdown.
	Conn *amqp.Connection

	// inb is the INBOUND governance handle every delivered message runs
	// through: observe → admission (rate limit / bulkhead / fault) → handler.
	// A message is a server request, so it uses the inbound model rather than
	// the outbound chain.
	inb *inbound.Inbound

	topics  []string
	prop    traffic.Propagator
	handler messaging.Handler

	mu       sync.Mutex
	channels []*amqp.Channel
	wg       sync.WaitGroup
	stopCh   chan struct{}
	stopOnce sync.Once
	stopErr  error
}

// newConsumer assembles one inbound instance: the connection (via the optional
// Driver bean) and the opt-in startup probe.
func newConsumer(ctx *gs.ContextProvider, name string, c ConsumerConfig, d Driver, handler messaging.Handler, runtime *governance.Runtime, mw messaging.Middleware) (*Consumer, error) {
	conn, err := d.CreateConn(ctx.Context, name, c.ConnConfig)
	if err != nil {
		return nil, err
	}
	// The inbound handle belongs to the consumer: a delivered message is a
	// server request, so it runs observe → admission → handler.
	inb, err := runtime.InboundFor("rabbitmq", label.ServiceLabel("rabbitmq", c.Vhost, c.URL))
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	return &Consumer{
		Conn:    conn,
		inb:     inb,
		topics:  append([]string(nil), c.Topics...),
		prop:    runtime.Traffic,
		handler: messaging.Recover(messaging.Wrap(handler, mw)),
		stopCh:  make(chan struct{}),
	}, nil
}

// Run declares and consumes every topic after the application signals
// readiness, then blocks until Stop. It implements [gs.Server].
func (c *Consumer) Run(ctx context.Context, sig gs.ReadySignal) error {
	<-sig.TriggerAndWait()

	for _, topic := range c.topics {
		ch, err := c.Conn.Channel()
		if err != nil {
			return errutil.Explain(err, "rabbitmq: open channel for %q", topic)
		}
		if _, err := ch.QueueDeclare(topic, false, false, false, false, nil); err != nil {
			_ = ch.Close()
			return errutil.Explain(err, "rabbitmq: declare queue %q", topic)
		}
		deliveries, err := ch.Consume(topic, "", false, false, false, false, nil)
		if err != nil {
			_ = ch.Close()
			return errutil.Explain(err, "rabbitmq: consume %q", topic)
		}
		c.mu.Lock()
		c.channels = append(c.channels, ch)
		c.mu.Unlock()
		c.wg.Add(1)
		go c.consumeLoop(topic, deliveries)
	}
	log.Info(ctx, log.TagAppDef, "rabbitmq consumer started", log.Strings("topics", c.topics))

	select {
	case <-ctx.Done():
		return nil
	case <-c.stopCh:
		return nil
	}
}

// consumeLoop drains one queue's deliveries: a handler error (or a governance
// refusal) nacks with requeue so the broker redelivers; success acks.
func (c *Consumer) consumeLoop(queue string, deliveries <-chan amqp.Delivery) {
	defer c.wg.Done()
	for d := range deliveries {
		// Extract the upstream W3C trace into a fresh ctx first, then declare the
		// consume's identity, so the executor's consumer span nests under the
		// producer's rather than starting a new trace root. The load-test marker
		// the producer put in the AMQP headers is re-entered into the same ctx.
		msgCtx := extractW3C(context.Background(), &d)
		msgCtx = c.prop.Extract(msgCtx, tableCarrier(d.Headers))
		herr := inbound.Chain(
			func(processCtx context.Context) error {
				return c.handler.Handle(processCtx, queue, fromDelivery(&d))
			},
			c.inboundMiddleware(queue),
		)(msgCtx)
		if herr != nil {
			var ref *inbound.Refusal
			if errors.As(herr, &ref) {
				// A governance refusal is not a handler failure. RabbitMQ requeues
				// to the FRONT of the queue, so an immediate nack would spin; wait
				// first (the message stays unacked, which also applies
				// backpressure), then requeue.
				log.Warn(msgCtx, log.TagAppDef, "rabbitmq consume refused by governance, retrying later",
					log.String("queue", queue), log.String("verdict", ref.Verdict().String()))
				time.Sleep(refusalDelay(ref))
				if err := d.Nack(false, true); err != nil {
					log.Warn(msgCtx, log.TagAppDef, "rabbitmq: nack failed, message may be redelivered", log.String("queue", queue), log.Err(err))
				}
				continue
			}
			log.Error(msgCtx, log.TagAppDef, herr, "rabbitmq consumer handler failed", log.String("queue", queue))
			if err := d.Nack(false, true); err != nil {
				log.Warn(msgCtx, log.TagAppDef, "rabbitmq: nack failed, message may be redelivered", log.String("queue", queue), log.Err(err))
			}
		} else if err := d.Ack(false); err != nil {
			log.Warn(msgCtx, log.TagAppDef, "rabbitmq: ack failed, message may be redelivered", log.String("queue", queue), log.Err(err))
		}
	}
}

// inboundMiddleware runs one delivery through the client's inbound handle:
// observe → admission → next.
func (c *Consumer) inboundMiddleware(queue string) inbound.Middleware {
	return func(next inbound.Handler) inbound.Handler {
		return func(ctx context.Context) error {
			// A delivery is the handling of one message: the consumer edge.
			op := inboundobserve.MessagingServerOp(ctx, c.prop, rabbitmqSystem, "process", queue)
			op.Observe.Log.Tag = accessTag
			return c.inb.Run(ctx, op, next)
		}
	}
}

// Stop closes every channel (which ends the delivery streams), waits for the
// loops, and closes the connection. It implements [gs.Server].
func (c *Consumer) Stop(context.Context) error {
	c.stopOnce.Do(func() {
		close(c.stopCh)
		c.mu.Lock()
		channels := c.channels
		c.mu.Unlock()
		for _, ch := range channels {
			_ = ch.Close()
		}
		c.wg.Wait()
		c.stopErr = c.Conn.Close()
	})
	return c.stopErr
}

// Refusal-requeue waits: bounded so a persistently-refusing instance cannot spin.
const (
	defaultRefusalDelay = 500 * time.Millisecond
	maxRefusalDelay     = 5 * time.Second
)

// refusalDelay is how long a refused delivery is held before requeueing.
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
