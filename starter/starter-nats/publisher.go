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
// ${spring.messaging.publisher.<name>} entry, over its own NATS connection.
// topic (a subject) is chosen per call.

package StarterNats

import (
	"context"

	"github.com/nats-io/nats.go"
	"go-spring.org/cloud/governance"
	"go-spring.org/cloud/governance/capability/label"
	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	"go-spring.org/cloud/messaging"
	"go-spring.org/cloud/traffic"
	"go-spring.org/spring/gs"
	"go.opentelemetry.io/otel/trace"
)

// Publisher sends envelopes to subjects chosen per call through its governed
// publish chain.
type Publisher struct {
	// inner is the publish chain: identity over governance over the raw
	// adapter. It lives here, not on the connection, so the Consumer never
	// carries a chain it does not use.
	inner innerConn

	// publish is the full publish chain: the shared prepare layers over
	// [Publisher.inner].
	publish messaging.PublishFunc
}

// newPublisher dials one outbound connection via the optional Driver bean and
// applies the opt-in startup connectivity check.
func newPublisher(ctx *gs.ContextProvider, name string, c PublisherConfig, d Driver,
	runtime *governance.Runtime) (*Publisher, error) {

	raw, err := d.CreateConn(ctx.Context, name, c.ConnConfig, runtime)
	if err != nil {
		return nil, err
	}
	// The publish chain is attached HERE, at the direction bean, so the
	// connection stays direction-neutral: observe → rate limit/breaker → fault
	// over the raw adapter, with the picker nil (NATS owns addressing).
	prop := runtime.Traffic
	serviceLabel := label.ServiceLabel("nats", c.URL)
	inner := newGovernedConn(newRawConn(raw),
		runtime.ExecutorFor("nats", serviceLabel, nil, c.Governance), prop, serviceLabel)
	publish := messaging.PublishChain(inner.Publish, messaging.EnsureID, messaging.LoadTest(prop))
	return &Publisher{inner: inner, publish: publish}, nil
}

// Publish sends msg to topic through the publish chain, which prepares
// the envelope, declares the operation, injects trace context and emits the
// signals.
func (p *Publisher) Publish(ctx context.Context, topic string, msg *messaging.Message) error {
	return p.publish(ctx, topic, msg)
}

// Close tears the publish chain down — the head's Release(true): the executor
// goes, then the connection drains, letting in-flight subscriptions finish
// before the underlying socket is closed. It is the gs destroy method.
func (p *Publisher) Close() error { return p.inner.Release(true) }

// --- The publish chain ---
//
// nats exposes no reject-capable middleware, so the chain is driven at the call
// site. It takes the envelope, not a nats.Msg, so every concern lives on a
// layer: prepare (message id + load-test marker), declare (governance executor),
// and the raw tail (encode + W3C + wire). A nats.Msg does not exist until the
// tail, which is why the key/header encoding is the tail's job.

// innerConn is the seam the connection's publish traffic runs through.
// nats.go offers no hook or plugin point, so this interface is the ONLY way to
// modify what happens under the driver's publish path.
//
// The default chain is prepare over governance over a raw adapter, and the
// embedded innerConn is where a custom layer goes: implement this interface
// (embed the head you found to inherit the methods you do not care about), then
// assign your layer over it. The chain under the layer keeps doing its job — the
// topics a layer rewrites are what the governance layer declares, and the
// executor still protects every call.
//
// Release follows the chain protocol: every layer takes away its OWN resources
// and passes the flag to the layer under it; [Publisher.Close] is the head's
// Release(true).
type innerConn interface {
	// Publish publishes msg to topic.
	Publish(ctx context.Context, topic string, msg *messaging.Message) error
	// Release releases the layer's own resources, then hands releaseRaw to
	// the layer under it.
	Release(releaseRaw bool) error
}

// rawConn is the adapter layer at the tail: it encodes the envelope into a
// nats.Msg (headers plus the reserved ordering-key header), injects the W3C
// trace context from the attempt ctx the layers above handed down, and makes the
// wire call. It holds the connection — the instance every call bottoms out in.
// [newRawConn] builds it.
type rawConn struct {
	conn *nats.Conn
}

// newRawConn wraps a raw connection as the chain's tail.
func newRawConn(conn *nats.Conn) *rawConn { return &rawConn{conn: conn} }

func (r *rawConn) Publish(ctx context.Context, topic string, msg *messaging.Message) error {
	nm := toNatsMsg(topic, msg)
	injectW3C(ctx, nm)
	return r.conn.PublishMsg(nm)
}

// Release drains the connection — with releaseRaw only: draining lets in-flight
// subscriptions finish before the underlying socket closes, which only the
// full teardown wants.
func (r *rawConn) Release(releaseRaw bool) error {
	if !releaseRaw {
		return nil
	}
	return r.conn.Drain()
}

// governedConn is the head layer: it names each publish, with its topic,
// declared as the call's semantic identity — runs it through the connection's
// governance executor (observe → rate limit/breaker → fault) over the layers
// below. The executor is the single emitter: it opens the span, records the
// durations and writes the access log from the declared operation.
// [newGovernedConn] builds it.
type governedConn struct {
	next    innerConn
	exec    chain.Executor
	prop    traffic.Propagator
	service string
}

// newGovernedConn builds the governed head over next. exec may be nil (a bare
// Publisher in tests): chain.Run then invokes the call directly.
func newGovernedConn(next innerConn, exec chain.Executor, prop traffic.Propagator, service string) *governedConn {
	return &governedConn{next: next, exec: exec, prop: prop, service: service}
}

func (g *governedConn) Publish(ctx context.Context, topic string, msg *messaging.Message) error {
	// A publish is a one-way hand-off to the broker: the producer edge.
	op := chain.MessagingOp(ctx, g.prop, trace.SpanKindProducer, natsSystem, "send", topic)
	op.Observe.Log.Tag = accessTag
	// Service is the identity a governance rule matches on.
	op.Service = g.service
	_, err := chain.Run(ctx, g.exec, op, func(callCtx context.Context, _ chain.Peer) (struct{}, error) {
		return struct{}{}, g.next.Publish(callCtx, topic, msg)
	})
	return err
}

// Release hands releaseRaw to the layer under it — this layer holds no
// resource.
func (g *governedConn) Release(releaseRaw bool) error { return g.next.Release(releaseRaw) }
