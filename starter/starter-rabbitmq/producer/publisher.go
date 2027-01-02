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

// publisher.go is the outbound entity: one messaging.Publisher bean per
// ${spring.messaging.publisher.<name>} entry, over its own AMQP connection.
// topic is a queue name (sent through the default exchange), chosen per
// call; one channel is opened lazily per topic.

package StarterRabbitMQProducer

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
	"go-spring.org/cloud/governance/dataplane/outbound"
	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
	"go-spring.org/cloud/messaging"
	"go-spring.org/cloud/traffic"
	"go-spring.org/log"
	"go-spring.org/starter-rabbitmq/common"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/goutil"
	"go-spring.org/stdlib/timeutil"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
)

// reconnectDelay is the fixed pause between recovery attempts after the broker
// connection drops. Recovery only learns the broker is back by dialing, so it
// polls at a fixed interval until it succeeds or the publisher is closed.
const reconnectDelay = time.Second

// Publisher sends envelopes to queues chosen per call. [Publisher.Conn]
// returns the raw connection, kept reachable for exchanges, custom routing and
// publisher confirms; a background supervisor replaces it when the broker
// connection drops.
type Publisher struct {
	// conn is the raw AMQP connection currently backing the instance; it is
	// swapped for a fresh one after a reconnect.
	conn atomic.Pointer[amqp.Connection]

	// dial opens a replacement connection through the instance's Driver. The
	// initial connection is dialed in [NewPublisher]; the supervisor dials
	// through the same Driver so a custom driver participates in recovery.
	dial func(ctx context.Context) (*amqp.Connection, error)

	// chain is the publish chain Publish runs through: identity over governance
	// over the raw adapter by default, so the default path is always declared
	// and protected. Reorganize it with [Publisher.SetPublishWrapper];
	// build-time only. It lives here, not on the client, so the Consumer never
	// carries a chain it does not use.
	chain InnerPublisher

	prop traffic.Propagator

	// lifeCtx is the publisher's own lifecycle context (values preserved from
	// the constructor ctx, cancellation owned by Close): the supervisor and its
	// reconnect dials end with Close, not with the startup ctx.
	lifeCtx context.Context
	cancel  context.CancelFunc

	mu       sync.Mutex
	channels map[string]*amqp.Channel
	closing  bool

	// publish is the full publish chain: the shared prepare layers over the
	// encode-and-send terminal.
	publish messaging.PublishFunc

	wg        sync.WaitGroup
	closeOnce sync.Once
	closeErr  error
}

// Conn returns the raw AMQP connection currently backing this publisher — the
// original object, not a wrapper. A read-only handle for AMQP features outside
// the publishing chain; publishing through it bypasses the chain. The instance
// replaces it after a reconnect, so callers must not retain it across a
// connection drop.
func (p *Publisher) Conn() *amqp.Connection { return p.conn.Load() }

// NewPublisher assembles one outbound instance: the connection (via the
// optional Driver bean), then the opt-in startup probe over it, then starts the
// connection supervisor that reconnects after the broker drops the connection.
func NewPublisher(ctx context.Context, name string, c PublisherConfig, d Driver, runtime *outbound.Runtime) (*Publisher, error) {
	conn, err := d.CreateConn(ctx, name, c, runtime)
	if err != nil {
		return nil, err
	}
	if err := common.Probe(ctx, c.ConnConfig, conn); err != nil {
		return nil, err
	}
	// The publishing chain is attached HERE, at the direction bean, so the
	// client stays direction-neutral: observe → rate limit/breaker → fault over
	// the raw adapter, with the picker nil (RabbitMQ owns addressing).
	serviceLabel := common.ServiceLabel(c.Vhost, c.URL)
	p := &Publisher{prop: runtime.Traffic}
	p.conn.Store(conn)
	p.dial = func(dctx context.Context) (*amqp.Connection, error) {
		return d.CreateConn(dctx, name, c, runtime)
	}
	p.lifeCtx, p.cancel = context.WithCancel(context.WithoutCancel(ctx))
	p.chain = newGovernedPublisher(newRawPublisher(p),
		runtime.ExecutorFor("rabbitmq", serviceLabel, nil, resilience.TimeoutRetry{Retry: c.Retry, Timeout: c.Timeout}), runtime.Traffic, serviceLabel, c.RetryWrites,
		func(ctx context.Context, queue string) (*amqp.Channel, error) {
			ch, err := p.channel(queue)
			if err != nil {
				return nil, errutil.Explain(err, "rabbitmq: open channel for %q", queue)
			}
			return ch, nil
		})
	p.publish = messaging.PublishChain(p.publishMessage, messaging.EnsureID, messaging.LoadTest(p.prop))
	p.wg.Add(1)
	goutil.Go(p.lifeCtx, func(context.Context) {
		defer p.wg.Done()
		p.supervise()
	}, goutil.InheritCancel)
	return p, nil
}

// supervise watches the current connection's close notification and restores
// the connection (and drops the channels opened on the dead one) until the
// publisher is closed. Each successful reconnect loops back to watch the new
// connection.
func (p *Publisher) supervise() {
	for {
		conn := p.Conn()
		if conn == nil {
			return
		}
		if !conn.IsClosed() {
			closeCh := conn.NotifyClose(make(chan *amqp.Error, 1))
			select {
			case <-p.lifeCtx.Done():
				return
			case <-closeCh:
			}
		}
		if p.lifeCtx.Err() != nil {
			return
		}
		log.Warn(p.lifeCtx, log.TagAppDef, "rabbitmq publisher connection lost; reconnecting")
		p.dropChannels()
		if !p.reconnect() {
			return
		}
	}
}

// reconnect redials through the Driver until a connection is restored or the
// publisher is closed, at a fixed interval between failed attempts. A
// successful dial swaps the connection in (unless Close won the race) and logs
// the recovery.
func (p *Publisher) reconnect() bool {
	if p.dial == nil {
		log.Error(p.lifeCtx, log.TagAppDef, errutil.Explain(nil, "rabbitmq: no dialer configured, cannot reconnect"),
			"rabbitmq publisher cannot reconnect")
		return false
	}
	for {
		if p.lifeCtx.Err() != nil {
			return false
		}
		conn, err := p.dial(p.lifeCtx)
		if err == nil {
			p.mu.Lock()
			if p.closing || p.lifeCtx.Err() != nil {
				p.mu.Unlock()
				_ = conn.Close()
				return false
			}
			p.conn.Store(conn)
			p.mu.Unlock()
			log.Info(p.lifeCtx, log.TagAppDef, "rabbitmq publisher reconnected")
			return true
		}
		if p.lifeCtx.Err() != nil {
			return false
		}
		// common.Dial already logged the dial failure.
		if !timeutil.Sleep(p.lifeCtx, reconnectDelay) {
			return false
		}
	}
}

// dropChannels closes and forgets every cached topic channel, so the next
// publish opens a fresh one on the current connection.
func (p *Publisher) dropChannels() {
	p.mu.Lock()
	channels := p.channels
	p.channels = nil
	p.mu.Unlock()
	for _, ch := range channels {
		_ = ch.Close()
	}
}

// SetPublishWrapper installs wrap over the publisher's chain from now on. wrap
// is handed the current head and must return a layer that delegates down to it —
// a layer that cuts the call off would bypass the executor.
//
// Build-time only: call it after the publisher bean is constructed and before
// the first publish.
func (p *Publisher) SetPublishWrapper(wrap func(InnerPublisher) InnerPublisher) {
	p.chain = wrap(p.chain)
}

// channel returns the (lazily opened + declared) channel for topic. Only the
// map access is under the mutex; the synchronous network calls (Channel and
// QueueDeclare) run outside it so one slow topic does not block the others. A
// cached channel that was closed (or a connection that was replaced) is
// discarded and a fresh channel is opened on the current connection.
func (p *Publisher) channel(topic string) (*amqp.Channel, error) {
	for {
		p.mu.Lock()
		if p.closing {
			p.mu.Unlock()
			return nil, errutil.Explain(nil, "rabbitmq: publisher is closed")
		}
		conn := p.Conn()
		if conn == nil || conn.IsClosed() {
			p.mu.Unlock()
			return nil, errutil.Explain(amqp.ErrClosed, "rabbitmq: connection is closed")
		}
		if ch, ok := p.channels[topic]; ok {
			if !ch.IsClosed() {
				p.mu.Unlock()
				return ch, nil
			}
			delete(p.channels, topic)
		}
		p.mu.Unlock()

		ch, err := conn.Channel()
		if err != nil {
			return nil, err
		}
		if _, err := ch.QueueDeclare(topic, false, false, false, false, nil); err != nil {
			_ = ch.Close()
			return nil, err
		}
		p.mu.Lock()
		if p.closing {
			p.mu.Unlock()
			_ = ch.Close()
			return nil, errutil.Explain(nil, "rabbitmq: publisher is closed")
		}
		if p.Conn() != conn {
			// A reconnect swapped the connection while this channel was being
			// prepared; drop it and retry on the current connection.
			p.mu.Unlock()
			_ = ch.Close()
			continue
		}
		if existing, ok := p.channels[topic]; ok && !existing.IsClosed() {
			p.mu.Unlock()
			_ = ch.Close()
			return existing, nil
		}
		if p.channels == nil {
			p.channels = make(map[string]*amqp.Channel)
		}
		p.channels[topic] = ch
		p.mu.Unlock()
		return ch, nil
	}
}

// Publish sends msg to the queue named topic through the publish chain.
func (p *Publisher) Publish(ctx context.Context, topic string, msg *messaging.Message) error {
	return p.publish(ctx, topic, msg)
}

// Ping reports whether the broker connection is still usable, through the public
// runtime probe. It is the capability the instance's health indicator probes.
func (p *Publisher) Ping(ctx context.Context) error {
	conn := p.Conn()
	if conn == nil {
		return errutil.Explain(nil, "rabbitmq: connection is closed")
	}
	return common.Ping(ctx, conn)
}

// publishMessage is the publish chain's terminal: it hands the encoded
// envelope to the chain head, which opens the queue's channel inside the
// governed call.
func (p *Publisher) publishMessage(ctx context.Context, topic string, msg *messaging.Message) error {
	return p.chain.Publish(ctx, nil, "", topic, false, false, publishingFor(msg))
}

// Close tears the publisher down through the chain protocol: it cancels the
// supervision/reconnect loop, then the head's Release() reaches the raw layer,
// which closes every channel and the current connection. It is the gs destroy
// method and is idempotent: repeated calls return the first result without
// releasing the chain again.
func (p *Publisher) Close() error {
	p.closeOnce.Do(func() {
		if p.cancel != nil {
			p.cancel()
		}
		p.closeErr = p.chain.Release()
		p.wg.Wait()
	})
	return p.closeErr
}

// --- Envelope <-> AMQP ---

// toAMQPTable converts envelope headers into an amqp.Table, returning nil for an
// empty map.
func toAMQPTable(h map[string]string) amqp.Table {
	if len(h) == 0 {
		return nil
	}
	t := make(amqp.Table, len(h))
	for k, v := range h {
		t[k] = v
	}
	return t
}

// publishingFor builds the AMQP message for an envelope.
func publishingFor(msg *messaging.Message) amqp.Publishing {
	headers := toAMQPTable(msg.Headers)
	if msg.Key != "" {
		if headers == nil {
			headers = amqp.Table{}
		}
		headers[common.HeaderMsgKey] = msg.Key
	}
	return amqp.Publishing{
		Body:      msg.Payload,
		Headers:   headers,
		MessageId: msg.Header(messaging.HeaderMessageID),
	}
}

// injectW3C inserts the current trace context into pub.Headers so the receiver
// can continue the trace across the broker. With no valid span on ctx it writes
// nothing.
func injectW3C(ctx context.Context, pub *amqp.Publishing) {
	if pub.Headers == nil {
		pub.Headers = amqp.Table{}
	}
	otel.GetTextMapPropagator().Inject(ctx, publishingCarrier{pub})
}

// publishingCarrier adapts an amqp.Publishing's Headers table to the OTel
// TextMapCarrier interface for context injection.
type publishingCarrier struct{ pub *amqp.Publishing }

func (c publishingCarrier) Get(key string) string {
	if v, ok := c.pub.Headers[key].(string); ok {
		return v
	}
	return ""
}

func (c publishingCarrier) Set(key, value string) {
	c.pub.Headers[key] = value
}

func (c publishingCarrier) Keys() []string {
	keys := make([]string, 0, len(c.pub.Headers))
	for k := range c.pub.Headers {
		keys = append(keys, k)
	}
	return keys
}

var _ propagation.TextMapCarrier = publishingCarrier{}

// amqp.Publishing carries a Headers table (amqp.Table) and every delivery
// echoes it back, so W3C trace context propagates cleanly across the broker.
// Injecting at the call site — where the raw adapter already holds the
// Publishing / Delivery — is what makes distributed traces link producer to
// consumer, which a connection-level wrapper cannot do.
//
// InnerPublisher is the seam a publisher's publishes run through. amqp091
// exposes no reject-capable middleware and delivers concrete channels, so this
// interface is the ONLY way to modify what happens under Publish.
//
// The default chain is the governance layer over a raw adapter, and
// [Publisher.SetPublishWrapper] is where a custom layer goes:
// implement this interface (embed the head you are handed to inherit the
// methods you do not care about) and return your layer wrapping it. The chain
// under the layer keeps doing its job — the topics a layer rewrites are what
// the identity layer declares, and the executor still protects every publish.
//
// Release follows the chain protocol: [Publisher.Close] is the head's
// Release(); the raw layer closes the channels and connection. The default
// head is called with a nil channel and opens one per publish, so a custom
// layer written against it passes nil down and sees no channel itself.
type InnerPublisher interface {
	// Publish publishes pub to exchange/routingKey on ch (a channel; channels
	// are not safe for concurrent use). The chain head opens the channel
	// itself on every call, so it is handed nil.
	Publish(ctx context.Context, ch *amqp.Channel, exchange, key string, mandatory, immediate bool, pub amqp.Publishing) error
	// Release releases this layer's own resources, then tears down the layer under
	// it.
	Release() error
}

// rawPublisher is the adapter layer and the chain's tail: it injects the W3C
// trace context into the publishing (from the attempt ctx the layers above
// handed down, so the traceparent carries the executor's span), makes the wire
// call, and owns the publisher's channel/connection teardown.
type rawPublisher struct{ p *Publisher }

// newRawPublisher builds the adapter layer for p.
func newRawPublisher(p *Publisher) *rawPublisher { return &rawPublisher{p: p} }

// Release closes every channel and the current connection.
func (r *rawPublisher) Release() error {
	p := r.p
	p.mu.Lock()
	p.closing = true
	channels := p.channels
	p.channels = nil
	p.mu.Unlock()
	for _, ch := range channels {
		_ = ch.Close()
	}
	if conn := p.Conn(); conn != nil {
		return conn.Close()
	}
	return nil
}

func (r *rawPublisher) Publish(ctx context.Context, ch *amqp.Channel, exchange, key string, mandatory, immediate bool, pub amqp.Publishing) error {
	injectW3C(ctx, &pub)
	return ch.PublishWithContext(ctx, exchange, key, mandatory, immediate, pub)
}

// governedPublisher is the head layer: it names each publish — with the
// topic (the exchange, or the queue when the default exchange routes by
// routing key) — and runs it through the connection's governance executor
// (observe → rate limit/breaker → fault) over the raw adapter. The executor is
// the single emitter: it opens the span, records the durations and writes the
// access log from the declared operation. Opening the queue's channel is part
// of the governed call, so a channel that cannot be opened is recorded and
// counted like a publish that fails. [newGovernedPublisher] builds it.
type governedPublisher struct {
	next        InnerPublisher
	exec        chain.Executor
	prop        traffic.Propagator
	service     string
	retryWrites bool

	// prepare opens the channel a publish to the queue named by key runs on.
	prepare func(ctx context.Context, key string) (*amqp.Channel, error)
}

// newGovernedPublisher builds the governed head over next. prepare is called
// inside every governed round.
func newGovernedPublisher(next InnerPublisher, exec chain.Executor, prop traffic.Propagator, service string, retryWrites bool,
	prepare func(ctx context.Context, key string) (*amqp.Channel, error)) *governedPublisher {
	return &governedPublisher{next: next, exec: exec, prop: prop, service: service, retryWrites: retryWrites, prepare: prepare}
}

// Release tears down the layer under it, then closes the executor this layer
// owns.
func (g *governedPublisher) Release() error {
	err := g.next.Release()
	_ = g.exec.Close()
	return err
}

func (g *governedPublisher) Publish(ctx context.Context, _ *amqp.Channel, exchange, key string, mandatory, immediate bool, pub amqp.Publishing) error {
	dest := exchange
	if dest == "" {
		// The default exchange routes by queue name carried in the routing key.
		dest = key
	}
	// A publish is a one-way hand-off to the broker: the producer edge.
	op := chain.MessagingOp(ctx, g.prop, trace.SpanKindProducer, common.System, "send", dest)
	op.Observe.Log.Tag = common.AccessTag
	// Service is the identity a governance rule matches on.
	op.Service = g.service
	// A publish is not idempotent: a governance retry sends a second message.
	op.NoRetry = !g.retryWrites
	_, err := chain.Run(ctx, g.exec, op, func(callCtx context.Context, _ chain.Peer) (struct{}, error) {
		ch, err := g.prepare(callCtx, key)
		if err != nil {
			return struct{}{}, err
		}
		return struct{}{}, g.next.Publish(callCtx, ch, exchange, key, mandatory, immediate, pub)
	})
	return err
}
