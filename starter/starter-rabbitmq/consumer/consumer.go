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

package StarterRabbitMQConsumer

import (
	"context"
	"errors"
	"sync"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
	"go-spring.org/cloud/governance/dataplane/inbound"
	inboundobserve "go-spring.org/cloud/governance/dataplane/inbound/observe"
	"go-spring.org/cloud/messaging"
	"go-spring.org/cloud/propagate"
	"go-spring.org/cloud/traffic"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	"go-spring.org/starter-rabbitmq/common"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/timeutil"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
)

// amqpConnection is the slice of *amqp.Connection the consumer uses: opening
// channels and closing the connection.
type amqpConnection interface {
	Channel() (*amqp.Channel, error)
	Close() error
}

// Consumer is the inbound server bean. [Consumer.Conn] is the raw connection the
// subscriptions and Channel calls bottom out in.
type Consumer struct {
	// Conn is the raw AMQP connection, held for the channels and the shutdown.
	Conn *amqp.Connection
	// conn is the same connection behind the narrow interface the lifecycle
	// uses.
	conn amqpConnection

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
	cancel   context.CancelFunc
	stopOnce sync.Once
	stopErr  error
}

// newConsumer assembles one inbound instance: the connection (via the optional
// Driver bean), then the opt-in startup probe over it.
func newConsumer(ctx *gs.ContextProvider, name string, c ConsumerConfig, d Driver, handler messaging.Handler, runtime *inbound.Runtime, mw messaging.Middleware) (*Consumer, error) {
	conn, err := d.CreateConn(ctx.Context, name, c, runtime)
	if err != nil {
		return nil, err
	}
	if err := common.Probe(ctx.Context, c.ConnConfig, conn); err != nil {
		return nil, err
	}
	// The inbound handle belongs to the consumer: a delivered message is a
	// server request, so it runs observe → admission → handler.
	inb, err := runtime.InboundFor("rabbitmq", common.ServiceLabel(c.Vhost, c.URL))
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	return &Consumer{
		Conn:    conn,
		conn:    conn,
		inb:     inb,
		topics:  append([]string(nil), c.Topics...),
		prop:    runtime.Traffic,
		handler: messaging.Recover(messaging.Wrap(handler, mw)),
	}, nil
}

// Run declares and consumes every topic first, then signals readiness and
// blocks until ctx is cancelled or Stop is called. AMQP's QueueDeclare and
// Consume are synchronous, so binding before TriggerAndWait means readiness
// implies the consumers are already subscribed, and a binding failure is a
// startup failure. Run only starts the loops and blocks; teardown belongs to
// [Consumer.Stop]. It implements [gs.Server].
func (c *Consumer) Run(ctx context.Context, sig gs.ReadySignal) error {
	loopCtx, cancel := context.WithCancel(ctx)
	c.mu.Lock()
	c.cancel = cancel
	c.mu.Unlock()
	defer cancel()

	for _, topic := range c.topics {
		if loopCtx.Err() != nil {
			return nil
		}
		ch, err := c.conn.Channel()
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
		if loopCtx.Err() != nil {
			c.mu.Unlock()
			_ = ch.Close()
			return nil
		}
		c.wg.Add(1)
		c.channels = append(c.channels, ch)
		c.mu.Unlock()
		go c.consumeLoop(loopCtx, topic, deliveries)
	}
	<-sig.TriggerAndWait()
	if loopCtx.Err() != nil {
		return nil
	}
	log.Info(ctx, log.TagAppDef, "rabbitmq consumer started", log.Strings("topics", c.topics))

	<-loopCtx.Done()
	return nil
}

// consumeLoop drains one queue's deliveries: a handler error (or a governance
// refusal) nacks with requeue so the broker redelivers; success acks.
func (c *Consumer) consumeLoop(loopCtx context.Context, queue string, deliveries <-chan amqp.Delivery) {
	defer c.wg.Done()
	for d := range deliveries {
		// Extract the upstream W3C trace onto the loop's ctx, then declare the
		// consume's identity, so the executor's consumer span nests under the
		// producer's rather than starting a new trace root. The load-test marker
		// the producer put in the AMQP headers is re-entered into the same ctx.
		// Deriving from loopCtx is what stops a handler still running when the
		// consumer is stopped.
		msgCtx := extractW3C(loopCtx, &d)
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
				if !timeutil.Sleep(loopCtx, refusalDelay(ref)) {
					// Stopped while waiting: the delivery stays unacked and is
					// requeued when the channel closes.
					return
				}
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
			op := inboundobserve.MessagingServerOp(ctx, c.prop, common.System, "process", queue)
			op.Observe.Log.Tag = common.AccessTag
			return c.inb.Run(ctx, op, next)
		}
	}
}

// Ping reports whether the broker connection is still usable, through the public
// runtime probe. It is the capability the instance's health indicator probes.
func (c *Consumer) Ping(ctx context.Context) error { return common.Ping(ctx, c.Conn) }

// Stop closes every channel (which ends the delivery streams), waits for the
// loops, and closes the connection. It is idempotent: repeated calls after the
// first cleanup only return. It implements [gs.Server].
func (c *Consumer) Stop(context.Context) error {
	c.close()
	return c.stopErr
}

// close runs the Stop cleanup: cancel the wait, close every channel, wait
// for the loops and close the connection. Run only starts and blocks; teardown
// belongs to Stop.
func (c *Consumer) close() {
	c.stopOnce.Do(func() {
		c.mu.Lock()
		cancel := c.cancel
		if cancel != nil {
			cancel()
		}
		channels := c.channels
		c.channels = nil
		c.mu.Unlock()
		for _, ch := range channels {
			_ = ch.Close()
		}
		c.wg.Wait()
		c.stopErr = c.conn.Close()
	})
}

// --- AMQP delivery <-> envelope ---

// fromDelivery builds a messaging.Message from a received amqp.Delivery,
// flattening the string-valued headers into the envelope form and lifting the
// reserved key header back into Message.Key.
func fromDelivery(d *amqp.Delivery) *messaging.Message {
	var headers map[string]string
	if len(d.Headers) > 0 {
		headers = make(map[string]string, len(d.Headers))
		for k, v := range d.Headers {
			if s, ok := v.(string); ok {
				headers[k] = s
			}
		}
	}
	m := &messaging.Message{
		Payload:   d.Body,
		Headers:   headers,
		Timestamp: d.Timestamp,
	}
	if key, ok := headers[common.HeaderMsgKey]; ok {
		m.Key = key
		delete(headers, common.HeaderMsgKey)
	}
	return m
}

// extractW3C pulls the upstream trace context out of d.Headers. Returns the
// input ctx unchanged when no context was propagated.
func extractW3C(ctx context.Context, d *amqp.Delivery) context.Context {
	if len(d.Headers) == 0 {
		return ctx
	}
	return otel.GetTextMapPropagator().Extract(ctx, deliveryCarrier{d})
}

// tableCarrier adapts an AMQP table to [propagate.Carrier]: only string
// values read — non-string table entries are not the marker's shape. A view:
// Set writes through.
type tableCarrier amqp.Table

var _ propagate.Carrier = tableCarrier(nil)

// Keys returns the table's keys, in no particular order.
func (t tableCarrier) Keys() []string {
	keys := make([]string, 0, len(t))
	for k := range t {
		keys = append(keys, k)
	}
	return keys
}

// Values returns the string value stored under key, nil otherwise.
func (t tableCarrier) Values(key string) []string {
	if v, ok := t[key].(string); ok && v != "" {
		return []string{v}
	}
	return nil
}

// Set stores value under key as a string, replacing.
func (t tableCarrier) Set(key, value string) {
	t[key] = value
}

// deliveryCarrier adapts an amqp.Delivery's Headers table to the OTel
// TextMapCarrier interface for context extraction. Extraction never mutates the
// delivery, so Set is a no-op.
type deliveryCarrier struct{ d *amqp.Delivery }

func (c deliveryCarrier) Get(key string) string {
	if v, ok := c.d.Headers[key].(string); ok {
		return v
	}
	return ""
}

func (c deliveryCarrier) Set(string, string) {}

func (c deliveryCarrier) Keys() []string {
	keys := make([]string, 0, len(c.d.Headers))
	for k := range c.d.Headers {
		keys = append(keys, k)
	}
	return keys
}

var _ propagation.TextMapCarrier = deliveryCarrier{}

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
