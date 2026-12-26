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

	amqp "github.com/rabbitmq/amqp091-go"
	"go-spring.org/cloud/governance/dataplane/outbound"
	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	"go-spring.org/cloud/messaging"
	"go-spring.org/cloud/traffic"
	"go-spring.org/spring/gs"
	"go-spring.org/starter-rabbitmq/common"
	"go-spring.org/stdlib/errutil"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
)

// Publisher sends envelopes to queues chosen per call. [Publisher.Conn] is the
// raw connection, kept reachable for exchanges, custom routing and publisher
// confirms.
type Publisher struct {
	// Conn is the raw AMQP connection — the original object, not a wrapper. A
	// read-only handle for AMQP features outside the publishing chain;
	// publishing through it bypasses the chain.
	Conn *amqp.Connection

	// chain is the publish chain Publish runs through: identity over governance
	// over the raw adapter by default, so the default path is always declared
	// and protected. Reorganize it with [Publisher.SetPublishWrapper];
	// build-time only. It lives here, not on the client, so the Consumer never
	// carries a chain it does not use.
	chain InnerPublisher

	prop traffic.Propagator

	mu       sync.Mutex
	channels map[string]*amqp.Channel

	// publish is the full publish chain: the shared prepare layers over the
	// encode-and-send terminal.
	publish messaging.PublishFunc
}

// newPublisher assembles one outbound instance: the connection (via the
// optional Driver bean), then the opt-in startup probe over it.
func newPublisher(ctx *gs.ContextProvider, name string, c PublisherConfig, d Driver, runtime *outbound.Runtime) (*Publisher, error) {
	conn, err := d.CreateConn(ctx.Context, name, c, runtime)
	if err != nil {
		return nil, err
	}
	if err := common.Probe(ctx.Context, c.ConnConfig, conn); err != nil {
		return nil, err
	}
	// The publishing chain is attached HERE, at the direction bean, so the
	// client stays direction-neutral: observe → rate limit/breaker → fault over
	// the raw adapter, with the picker nil (RabbitMQ owns addressing).
	serviceLabel := common.ServiceLabel(c.Vhost, c.URL)
	p := &Publisher{Conn: conn, prop: runtime.Traffic}
	p.chain = newGovernedPublisher(newRawPublisher(p),
		runtime.ExecutorFor("rabbitmq", serviceLabel, nil, c.TimeoutRetry), runtime.Traffic, serviceLabel)
	p.publish = messaging.PublishChain(p.publishMessage, messaging.EnsureID, messaging.LoadTest(p.prop))
	return p, nil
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

// channel returns the (lazily opened + declared) channel for topic.
func (p *Publisher) channel(topic string) (*amqp.Channel, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if ch, ok := p.channels[topic]; ok {
		return ch, nil
	}
	ch, err := p.Conn.Channel()
	if err != nil {
		return nil, err
	}
	if _, err := ch.QueueDeclare(topic, false, false, false, false, nil); err != nil {
		_ = ch.Close()
		return nil, err
	}
	if p.channels == nil {
		p.channels = make(map[string]*amqp.Channel)
	}
	p.channels[topic] = ch
	return ch, nil
}

// Publish sends msg to the queue named topic through the publish chain.
func (p *Publisher) Publish(ctx context.Context, topic string, msg *messaging.Message) error {
	return p.publish(ctx, topic, msg)
}

// Ping reports whether the broker connection is still usable, through the public
// runtime probe. It is the capability the instance's health indicator probes.
func (p *Publisher) Ping(ctx context.Context) error { return common.Ping(ctx, p.Conn) }

// publishMessage is the publish chain's terminal: it opens the topic's
// channel and publishes the encoded envelope through the guarded seam.
func (p *Publisher) publishMessage(ctx context.Context, topic string, msg *messaging.Message) error {
	ch, err := p.channel(topic)
	if err != nil {
		return errutil.Explain(err, "rabbitmq: open channel for %q", topic)
	}
	return guardedPublish(ctx, p.chain, ch, "", topic, false, false, publishingFor(msg))
}

// Close tears the publisher down through the chain protocol: the head's
// Release(true) reaches the raw layer, which closes every channel and the
// connection. It is the gs destroy method.
func (p *Publisher) Close() error { return p.chain.Release(true) }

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

// Why the resilience guard is a call-site helper rather than a wrapped channel:
//
//  1. amqp091-go has no official OTel instrumentation, and this starter's bean
//     is an *amqp.Connection — channels, publishes and deliveries are all
//     created by the caller, so the starter has no seam to auto-instrument. A
//     wrapper would have to re-expose the whole Channel surface (Publish,
//     Consume, Get, Ack, Qos, ExchangeDeclare, ...) and would still miss anything
//     the caller does on the raw connection.
//
//  2. amqp.Publishing carries a Headers table (amqp.Table) and every delivery
//     echoes it back, so W3C trace context propagates cleanly across the broker.
//     Injecting at the call site — right where the caller already holds the
//     Publishing / Delivery — is what makes distributed traces link producer to
//     consumer, which a connection-level wrapper cannot do.
//
// InnerPublisher is the seam a connection's publishes run through. amqp091
// exposes no reject-capable middleware and delivers a concrete connection, so
// this interface is the ONLY way to modify what happens under the promoted
// Publish.
//
// The default chain is the identity layer over the governance layer over a raw
// adapter, and [Publisher.SetPublishWrapper] is where a custom layer goes:
// implement this interface (embed the head you are handed to inherit the
// methods you do not care about) and return your layer wrapping it. The chain
// under the layer keeps doing its job — the topics a layer rewrites are what
// the identity layer declares, and the executor still protects every publish.
//
// Release follows the chain protocol: [Publisher.Close] is the head's
// Release(true); the raw layer closes the channels and connection only when
// releaseRaw is true.
type InnerPublisher interface {
	// Publish publishes pub to exchange/routingKey on ch (a caller-created
	// channel; channels are not safe for concurrent use).
	Publish(ctx context.Context, ch *amqp.Channel, exchange, key string, mandatory, immediate bool, pub amqp.Publishing) error
	// Release releases the layer's own resources, then hands releaseRaw to
	// the layer under it.
	Release(releaseRaw bool) error
}

// rawPublisher is the adapter layer and the chain's tail: it injects the W3C
// trace context into the publishing (from the attempt ctx the layers above
// handed down, so the traceparent carries the executor's span), makes the wire
// call, and owns the publisher's channel/connection teardown.
type rawPublisher struct{ p *Publisher }

// newRawPublisher builds the adapter layer for p.
func newRawPublisher(p *Publisher) *rawPublisher { return &rawPublisher{p: p} }

// Release closes every channel and the connection when releaseRaw is true; a
// partial-depth release leaves them untouched.
func (r *rawPublisher) Release(releaseRaw bool) error {
	if !releaseRaw {
		return nil
	}
	p := r.p
	p.mu.Lock()
	for _, ch := range p.channels {
		_ = ch.Close()
	}
	p.channels = nil
	p.mu.Unlock()
	return p.Conn.Close()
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
// access log from the declared operation. [newGovernedPublisher] builds it.
type governedPublisher struct {
	next    InnerPublisher
	exec    chain.Executor
	prop    traffic.Propagator
	service string
}

// newGovernedPublisher builds the governed head over next. exec may be nil (a
// bare Publisher in tests): chain.Run then invokes the publish directly.
func newGovernedPublisher(next InnerPublisher, exec chain.Executor, prop traffic.Propagator, service string) *governedPublisher {
	return &governedPublisher{next: next, exec: exec, prop: prop, service: service}
}

// Release hands releaseRaw to the layer under it — this layer holds no
// resource.
func (g *governedPublisher) Release(releaseRaw bool) error { return g.next.Release(releaseRaw) }

func (g *governedPublisher) Publish(ctx context.Context, ch *amqp.Channel, exchange, key string, mandatory, immediate bool, pub amqp.Publishing) error {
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
	_, err := chain.Run(ctx, g.exec, op, func(callCtx context.Context, _ chain.Peer) (struct{}, error) {
		return struct{}{}, g.next.Publish(callCtx, ch, exchange, key, mandatory, immediate, pub)
	})
	return err
}

// guardedPublish publishes pub to exchange/routingKey on ch, routed through
// the publisher's chain when governance is enabled. When governance is disabled
// this behaves exactly like ch.PublishWithContext. On rejection (rate-limit or
// open circuit) the returned error is a resilience sentinel and the underlying
// publish is never invoked.
//
// It is a thin convenience over an [InnerPublisher] head; the publish declares
// its identity, and the publish is driven inside the executor, so pub is a
// copy — a caller that needs the injected headers back on its own Publishing
// should publish directly instead.
func guardedPublish(ctx context.Context, head InnerPublisher, ch *amqp.Channel, exchange, key string, mandatory, immediate bool, pub amqp.Publishing) error {
	return head.Publish(ctx, ch, exchange, key, mandatory, immediate, pub)
}
