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
	"sync/atomic"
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
	"go-spring.org/stdlib/goutil"
	"go-spring.org/stdlib/timeutil"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
)

// reconnectDelay is the fixed pause between recovery attempts after the broker
// connection drops. Recovery is a background loop that only learns the broker
// is back by dialing, so it polls at a fixed interval until it succeeds or the
// consumer is stopped.
const reconnectDelay = time.Second

// Consumer is the inbound server bean. [Consumer.Conn] returns the raw
// connection the subscriptions and Channel calls bottom out in.
type Consumer struct {
	// conn is the raw AMQP connection currently backing the instance; it is
	// swapped for a fresh one after a reconnect.
	conn atomic.Pointer[amqp.Connection]

	// dial opens a replacement connection through the instance's Driver. The
	// initial connection is dialed in [NewConsumer]; reconnect dials through
	// the same Driver so a custom driver participates in recovery.
	dial func(ctx context.Context) (*amqp.Connection, error)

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
	closing  bool
	wg       sync.WaitGroup
	cancel   context.CancelFunc
	stopOnce sync.Once
	stopErr  error
}

// subscription is one queue's binding on a connection: its channel and the
// delivery stream, owned by the current connection generation.
type subscription struct {
	topic      string
	ch         *amqp.Channel
	deliveries <-chan amqp.Delivery
}

// Conn returns the raw AMQP connection currently backing this consumer. The
// instance replaces it after a reconnect, so a caller that keeps the returned
// connection or a channel opened on it across a connection drop is holding a
// dead one; call Conn() again to obtain the live connection.
func (c *Consumer) Conn() *amqp.Connection { return c.conn.Load() }

// NewConsumer assembles one inbound instance: the connection (via the optional
// Driver bean), then the opt-in startup probe over it.
func NewConsumer(ctx context.Context, name string, c ConsumerConfig, d Driver, handler messaging.Handler, runtime *inbound.Runtime, mw messaging.Middleware) (*Consumer, error) {
	conn, err := d.CreateConn(ctx, name, c, runtime)
	if err != nil {
		return nil, err
	}
	if err := common.Probe(ctx, c.ConnConfig, conn); err != nil {
		return nil, err
	}
	// The inbound handle belongs to the consumer: a delivered message is a
	// server request, so it runs observe → admission → handler.
	inb, err := runtime.InboundFor("rabbitmq", common.ServiceLabel(c.Vhost, c.URL))
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	cons := &Consumer{
		inb:     inb,
		topics:  append([]string(nil), c.Topics...),
		prop:    runtime.Traffic,
		handler: messaging.Recover(messaging.Wrap(handler, mw)),
	}
	cons.conn.Store(conn)
	cons.dial = func(dctx context.Context) (*amqp.Connection, error) {
		return d.CreateConn(dctx, name, c, runtime)
	}
	return cons, nil
}

// Run declares and consumes every topic first, then signals readiness and
// blocks until ctx is cancelled or Stop is called. AMQP's QueueDeclare and
// Consume are synchronous, so binding before TriggerAndWait means readiness
// implies the consumers are already subscribed, and a binding failure is a
// startup failure. The delivery loops start only after the readiness barrier,
// so a message is not handled before the application is ready. Every exit
// before the barrier calls TriggerAndWait (or returns an error, which the
// kernel intercepts), so the barrier cannot hang when ctx is cancelled
// meanwhile.
//
// After readiness, a lost connection or channel (the broker closed it, or a
// queue error closed one channel) is recovered in place: Run logs the loss,
// redials through the Driver at a fixed interval when the connection is
// closed, redeclares and resubscribes every topic, and starts a fresh
// generation of delivery loops. The recovery loop runs until it succeeds or
// ctx is cancelled / Stop is called. Run only starts the loops and blocks;
// teardown belongs to [Consumer.Stop]. It implements [gs.Server].
func (c *Consumer) Run(ctx context.Context, sig gs.ReadySignal) error {
	loopCtx, cancel := context.WithCancel(ctx)
	c.mu.Lock()
	c.cancel = cancel
	c.mu.Unlock()
	defer cancel()

	subs, err := c.subscribe(loopCtx, c.Conn())
	if err != nil {
		if loopCtx.Err() != nil {
			<-sig.TriggerAndWait()
			return nil
		}
		return err
	}
	if !c.install(c.Conn(), subs) {
		closeSubscriptions(subs)
		<-sig.TriggerAndWait()
		return nil
	}
	<-sig.TriggerAndWait()
	if loopCtx.Err() != nil {
		return nil
	}
	lost := c.startLoops(loopCtx, subs)
	if lost == nil {
		return nil
	}
	log.Info(ctx, log.TagAppDef, "rabbitmq consumer started", log.Strings("topics", c.topics))

	for {
		select {
		case <-loopCtx.Done():
			return nil
		case <-lost:
			if loopCtx.Err() != nil {
				return nil
			}
			log.Warn(loopCtx, log.TagAppDef, "rabbitmq consumer connection lost; recovering",
				log.Strings("topics", c.topics))
			lost = c.recover(loopCtx)
			if lost == nil {
				return nil
			}
		}
	}
}

// subscribe opens one channel per topic on conn, declares the queue and starts
// consuming it. A failure closes the channels opened so far and returns the
// explained error, so a partial generation never leaks.
func (c *Consumer) subscribe(ctx context.Context, conn *amqp.Connection) ([]subscription, error) {
	subs := make([]subscription, 0, len(c.topics))
	for _, topic := range c.topics {
		if ctx.Err() != nil {
			closeSubscriptions(subs)
			return nil, ctx.Err()
		}
		ch, err := conn.Channel()
		if err != nil {
			closeSubscriptions(subs)
			return nil, errutil.Explain(err, "rabbitmq: open channel for %q", topic)
		}
		if _, err := ch.QueueDeclare(topic, false, false, false, false, nil); err != nil {
			_ = ch.Close()
			closeSubscriptions(subs)
			return nil, errutil.Explain(err, "rabbitmq: declare queue %q", topic)
		}
		deliveries, err := ch.Consume(topic, "", false, false, false, false, nil)
		if err != nil {
			_ = ch.Close()
			closeSubscriptions(subs)
			return nil, errutil.Explain(err, "rabbitmq: consume %q", topic)
		}
		subs = append(subs, subscription{topic: topic, ch: ch, deliveries: deliveries})
	}
	return subs, nil
}

// closeSubscriptions closes every channel in subs.
func closeSubscriptions(subs []subscription) {
	for _, s := range subs {
		_ = s.ch.Close()
	}
}

// install publishes a generation's connection and channels to the shared state
// Stop reads. It reports false when Stop has already taken over, so the caller
// closes what it built instead of installing it.
func (c *Consumer) install(conn *amqp.Connection, subs []subscription) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closing {
		return false
	}
	if conn != nil {
		c.conn.Store(conn)
	}
	c.channels = make([]*amqp.Channel, 0, len(subs))
	for _, s := range subs {
		c.channels = append(c.channels, s.ch)
	}
	return true
}

// takeChannels detaches the current generation's channels for closing.
func (c *Consumer) takeChannels() []*amqp.Channel {
	c.mu.Lock()
	defer c.mu.Unlock()
	chs := c.channels
	c.channels = nil
	return chs
}

// startLoops starts one delivery loop per subscription and returns the channel
// this generation's loops signal when their delivery stream ends unexpectedly.
// Each generation gets its own signal channel, so a late signal from an old
// generation cannot be mistaken for the new one's loss. It returns nil when Stop
// has already set closing: the WaitGroup Add happens under the same mutex Stop
// holds, so Add can never race a Stop's Wait.
func (c *Consumer) startLoops(loopCtx context.Context, subs []subscription) chan struct{} {
	c.mu.Lock()
	if c.closing {
		c.mu.Unlock()
		return nil
	}
	c.wg.Add(len(subs))
	c.mu.Unlock()
	lost := make(chan struct{}, 1)
	for _, sub := range subs {
		goutil.Go(loopCtx, func(ctx context.Context) {
			c.consumeLoop(loopCtx, sub.topic, sub.deliveries, lost)
		}, goutil.InheritCancel)
	}
	return lost
}

// recover rebuilds the subscriptions after a loss: it closes the dead
// generation's channels, reuses the connection when it is still open and redials
// through the Driver otherwise (retrying at a fixed interval), redeclares and
// resubscribes every topic, swaps the connection/channels in, and starts the
// new generation of loops. It returns nil when the consumer was stopped while
// recovering.
func (c *Consumer) recover(loopCtx context.Context) chan struct{} {
	for _, ch := range c.takeChannels() {
		_ = ch.Close()
	}
	if c.dial == nil {
		log.Error(loopCtx, log.TagAppDef, errutil.Explain(nil, "rabbitmq: no dialer configured, cannot reconnect"),
			"rabbitmq consumer cannot reconnect")
		return nil
	}
	for {
		if loopCtx.Err() != nil {
			return nil
		}
		conn := c.Conn()
		fresh := false
		if conn == nil || conn.IsClosed() {
			var err error
			conn, err = c.dial(loopCtx)
			if err != nil {
				if loopCtx.Err() != nil {
					return nil
				}
				// common.Dial already logged the dial failure.
				if !timeutil.Sleep(loopCtx, reconnectDelay) {
					return nil
				}
				continue
			}
			fresh = true
		}
		subs, err := c.subscribe(loopCtx, conn)
		if err != nil {
			if fresh {
				_ = conn.Close()
			}
			if loopCtx.Err() != nil {
				return nil
			}
			log.Warn(loopCtx, log.TagAppDef, "rabbitmq consumer resubscribe failed; retrying", log.Err(err))
			if !timeutil.Sleep(loopCtx, reconnectDelay) {
				return nil
			}
			continue
		}
		if !c.install(conn, subs) {
			closeSubscriptions(subs)
			if fresh {
				_ = conn.Close()
			}
			return nil
		}
		lost := c.startLoops(loopCtx, subs)
		if lost == nil {
			return nil
		}
		log.Info(loopCtx, log.TagAppDef, "rabbitmq consumer reconnected",
			log.Bool("new_connection", fresh), log.Strings("topics", c.topics))
		return lost
	}
}

// consumeLoop drains one queue's deliveries: a handler error (or a governance
// refusal) nacks with requeue so the broker redelivers; success acks. When the
// delivery stream closes while the consumer is still running, it signals the
// generation's lost channel so Run recovers the subscriptions.
func (c *Consumer) consumeLoop(loopCtx context.Context, queue string, deliveries <-chan amqp.Delivery, lost chan<- struct{}) {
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
	// During Stop loopCtx is cancelled before the channels close; otherwise the
	// stream ended because the channel or connection died.
	if loopCtx.Err() == nil {
		select {
		case lost <- struct{}{}:
		default:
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
func (c *Consumer) Ping(ctx context.Context) error {
	conn := c.Conn()
	if conn == nil {
		return errutil.Explain(nil, "rabbitmq: connection is closed")
	}
	return common.Ping(ctx, conn)
}

// Stop closes every channel (which ends the delivery streams), waits for the
// loops, and closes the connection. It is idempotent: repeated calls after the
// first cleanup only return. It implements [gs.Server].
func (c *Consumer) Stop(context.Context) error {
	c.close()
	return c.stopErr
}

// close runs the Stop cleanup: mark the consumer closing, cancel the wait (which
// also stops any reconnect loop), close every channel, wait for the loops and
// close the current connection. Run only starts and blocks; teardown belongs to
// Stop.
func (c *Consumer) close() {
	c.stopOnce.Do(func() {
		c.mu.Lock()
		c.closing = true
		cancel := c.cancel
		channels := c.channels
		c.channels = nil
		c.mu.Unlock()
		if cancel != nil {
			cancel()
		}
		for _, ch := range channels {
			_ = ch.Close()
		}
		c.wg.Wait()
		if conn := c.Conn(); conn != nil {
			c.stopErr = conn.Close()
		}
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
