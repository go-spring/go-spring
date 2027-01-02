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

package StarterNATSProducer

import (
	"context"
	"sync"

	"github.com/nats-io/nats.go"
	"go-spring.org/cloud/governance/dataplane/outbound"
	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
	"go-spring.org/cloud/messaging"
	"go-spring.org/cloud/traffic"
	"go-spring.org/starter-nats/common"
	"go.opentelemetry.io/otel/trace"
)

// Publisher sends envelopes to subjects chosen per call through its governed
// publish chain.
type Publisher struct {
	// conn is the underlying NATS connection, held privately for Ping and for
	// the chain's drain on Close.
	conn *nats.Conn

	// chain is the publish chain: identity over governance over the raw
	// adapter. It lives here, not on the connection, so the Consumer never
	// carries a chain it does not use. Reorganize it with
	// [Publisher.SetPublishWrapper]; build-time only.
	chain InnerPublisher

	// publish is the full publish chain: the shared prepare layers over
	// [Publisher.chain].
	publish messaging.PublishFunc

	closeOnce sync.Once
	closeErr  error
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

// NewPublisher dials one outbound connection via the optional Driver bean and
// applies the opt-in startup connectivity check.
func NewPublisher(ctx context.Context, name string, c PublisherConfig, d Driver,
	runtime *outbound.Runtime) (*Publisher, error) {

	raw, err := d.CreateProducerConn(ctx, name, c, runtime)
	if err != nil {
		return nil, err
	}
	if err := common.CheckStartupConnectivity(ctx, name, raw, c.ConnConfig); err != nil {
		return nil, err
	}
	// The publish chain is attached HERE, at the direction bean, so the
	// connection stays direction-neutral: observe → rate limit/breaker → fault
	// over the raw adapter, with the picker nil (NATS owns addressing).
	prop := runtime.Traffic
	serviceLabel := common.ServiceLabel(c.URL)
	p := &Publisher{conn: raw, chain: newGovernedConn(newRawConn(raw),
		runtime.ExecutorFor(common.System, serviceLabel, nil, resilience.TimeoutRetry{Retry: c.Governance.Retry, Timeout: c.Governance.Timeout}), prop, serviceLabel, c.RetryWrites)}
	p.publish = messaging.PublishChain(p.send, messaging.EnsureID, messaging.LoadTest(prop))
	return p, nil
}

// send is the publish chain's terminal: it publishes through the current chain
// head, so a layer installed with [Publisher.SetPublishWrapper] takes effect.
func (p *Publisher) send(ctx context.Context, topic string, msg *messaging.Message) error {
	return p.chain.Publish(ctx, topic, msg)
}

// Publish sends msg to topic through the publish chain, which prepares
// the envelope, declares the operation, injects trace context and emits the
// signals.
func (p *Publisher) Publish(ctx context.Context, topic string, msg *messaging.Message) error {
	return p.publish(ctx, topic, msg)
}

// Ping reports whether the broker is reachable, through the underlying
// connection. It is the capability the instance's health indicator probes.
func (p *Publisher) Ping(ctx context.Context) error { return common.Ping(ctx, p.conn) }

// Close tears the publish chain down — the head's Release(): the connection
// drains first, letting in-flight subscriptions finish before the underlying
// socket is closed, then the executor closes. Close is idempotent: repeated
// calls return the first result. It is the gs destroy method.
func (p *Publisher) Close() error {
	p.closeOnce.Do(func() {
		p.closeErr = p.chain.Release()
	})
	return p.closeErr
}

// --- The publish chain ---
//
// nats exposes no reject-capable middleware, so the chain is driven at the call
// site. It takes the envelope, not a nats.Msg, so every concern lives on a
// layer: prepare (message id + load-test marker), declare (governance executor),
// and the raw tail (encode + W3C + wire). A nats.Msg does not exist until the
// tail, which is why the key/header encoding is the tail's job.

// InnerPublisher is the seam the connection's publish traffic runs through.
// nats.go offers no hook or plugin point, so this interface is the ONLY way to
// modify what happens under the driver's publish path.
//
// The default chain is prepare over governance over a raw adapter, and
// [Publisher.SetPublishWrapper] is where a custom layer goes: implement this
// interface (embed the head you are handed to inherit the methods you do not
// care about) and return your layer wrapping it. The chain under the layer
// keeps doing its job — the
// topics a layer rewrites are what the governance layer declares, and the
// executor still protects every call.
//
// Release follows the chain protocol: every layer takes away its OWN resources
// and tears down the layer under it; [Publisher.Close] is the head's Release().
type InnerPublisher interface {
	// Publish publishes msg to topic.
	Publish(ctx context.Context, topic string, msg *messaging.Message) error
	// Release releases this layer's own resources, then tears down the layer under
	// it.
	Release() error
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
	nm := common.ToNatsMsg(topic, msg)
	common.InjectW3C(ctx, nm)
	return r.conn.PublishMsg(nm)
}

// Release drains the connection, letting in-flight subscriptions finish before
// the underlying socket closes.
func (r *rawConn) Release() error {
	return r.conn.Drain()
}

// governedConn is the head layer: it names each publish, with its topic,
// declared as the call's semantic identity — runs it through the connection's
// governance executor (observe → rate limit/breaker → fault) over the layers
// below. The executor is the single emitter: it opens the span, records the
// durations and writes the access log from the declared operation.
// [newGovernedConn] builds it.
type governedConn struct {
	next        InnerPublisher
	exec        chain.Executor
	prop        traffic.Propagator
	service     string
	retryWrites bool
}

// newGovernedConn builds the governed head over next.
func newGovernedConn(next InnerPublisher, exec chain.Executor, prop traffic.Propagator, service string, retryWrites bool) *governedConn {
	return &governedConn{next: next, exec: exec, prop: prop, service: service, retryWrites: retryWrites}
}

func (g *governedConn) Publish(ctx context.Context, topic string, msg *messaging.Message) error {
	// A publish is a one-way hand-off to the broker: the producer edge.
	op := chain.MessagingOp(ctx, g.prop, trace.SpanKindProducer, common.System, "send", topic)
	op.Observe.Log.Tag = common.AccessTag
	// Service is the identity a governance rule matches on.
	op.Service = g.service
	// A publish is not idempotent: a governance retry sends a second message.
	op.NoRetry = !g.retryWrites
	_, err := chain.Run(ctx, g.exec, op, func(callCtx context.Context, _ chain.Peer) (struct{}, error) {
		return struct{}{}, g.next.Publish(callCtx, topic, msg)
	})
	return err
}

// Release tears down the layer under it, then closes the executor this layer
// owns.
func (g *governedConn) Release() error {
	err := g.next.Release()
	_ = g.exec.Close()
	return err
}
