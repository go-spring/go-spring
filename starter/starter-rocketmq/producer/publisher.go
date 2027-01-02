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
// ${spring.messaging.publisher.<name>} entry, over one started producer.
// destination (a topic) is chosen per call.

package StarterRocketMQProducer

import (
	"context"
	"sync"

	"github.com/apache/rocketmq-client-go/v2"
	"github.com/apache/rocketmq-client-go/v2/primitive"
	"github.com/apache/rocketmq-client-go/v2/producer"
	"go-spring.org/cloud/governance/dataplane/outbound"
	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
	"go-spring.org/cloud/messaging"
	"go-spring.org/cloud/traffic"
	"go-spring.org/starter-rocketmq/common"
	"go.opentelemetry.io/otel/trace"
)

// Publisher produces envelopes to topics chosen per call through one started
// producer. The producer's lifecycle is the publisher's: the chain's raw tail
// shuts it down, so the publisher owns every resource it created.
type Publisher struct {
	// cfg is the connection config, held for the runtime Ping probe.
	cfg common.ConnConfig

	// chain is the publish chain the envelope's send runs through. Reorganize
	// it with [Publisher.SetPublishWrapper]; build-time only.
	chain   InnerPublisher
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

// NewPublisher assembles one outbound instance: one started producer via the
// optional Driver bean, then the producer head attached HERE at the direction
// bean — identity over governance over the raw producer.
func NewPublisher(ctx context.Context, name string, c PublisherConfig, d Driver, runtime *outbound.Runtime) (*Publisher, error) {
	p, err := d.CreateProducer(ctx, name, c.ConnConfig, runtime,
		producer.WithGroupName("go-spring-"+name))
	if err != nil {
		return nil, err
	}
	// The startup probe belongs to the direction bean, not the driver: it runs
	// only after the driver has returned the complete client. A failed probe
	// closes the client the driver just created.
	if err := common.Probe(ctx, c.ConnConfig); err != nil {
		_ = p.Shutdown()
		return nil, err
	}
	prop := runtime.Traffic
	serviceLabel := common.ServiceLabel(c.NameServers)
	pub := &Publisher{
		cfg: c.ConnConfig,
		chain: newGovernedProducer(&rawProducer{p: p},
			runtime.ExecutorFor(common.System, serviceLabel, nil, resilience.TimeoutRetry{Retry: c.Retry, Timeout: c.Timeout}), prop, serviceLabel, c.RetryWrites),
	}
	pub.publish = messaging.PublishChain(pub.sendSync, messaging.EnsureID, messaging.LoadTest(prop))
	return pub, nil
}

// sendSync is the publish chain's terminal: it turns the broker-neutral
// envelope into a RocketMQ message and sends it synchronously through the
// guarded producer.
func (p *Publisher) sendSync(ctx context.Context, topic string, msg *messaging.Message) error {
	m := primitive.NewMessage(topic, msg.Payload)
	if msg.Key != "" {
		m.WithKeys([]string{msg.Key})
	}
	for k, v := range msg.Headers {
		m.WithProperty(k, v)
	}
	_, err := p.chain.SendSync(ctx, m)
	return err
}

// Publish sends msg to topic through the guarded send seam, which declares
// the operation and runs it under the resilience executor.
func (p *Publisher) Publish(ctx context.Context, topic string, msg *messaging.Message) error {
	return p.publish(ctx, topic, msg)
}

// Ping reports whether the configured name servers are reachable, through a
// bounded TCP sweep. It is the capability the instance's health indicator
// probes. rocketmq-client-go exposes no liveness call on Producer (a send would
// publish a message), so the check is address reachability, not a broker round
// trip.
func (p *Publisher) Ping(ctx context.Context) error { return common.Ping(ctx, p.cfg) }

// Close tears the publish chain down — the head's Release(): the producer
// shuts down at the raw tail. It is the gs destroy method and is idempotent:
// repeated calls return the first result without releasing the chain again.
func (p *Publisher) Close() error {
	p.closeOnce.Do(func() {
		p.closeErr = p.chain.Release()
	})
	return p.closeErr
}

// -----------------------------------------------------------------------------
// Resilience guard
// -----------------------------------------------------------------------------

// InnerPublisher is the seam a producer's synchronous send runs through, one
// chain per producer. rocketmq-client-go offers no hook or plugin point, so
// this interface is the ONLY way to modify what happens under [governedProducer.SendSync].
//
// The default chain is the identity layer over the governance layer over a raw
// adapter, and it is where a custom layer goes: implement this interface (embed
// the head you found to inherit the methods you do not care about), then wrap
// the head [newGovernedProducer] returns. The chain under the layer keeps doing
// its job — the topics a layer rewrites are what the identity layer declares,
// and the executor still protects every send.
//
// Release follows the chain protocol: every layer takes away its OWN resources
// and tears down the layer under it; [Publisher.Close] is the head's Release().
type InnerPublisher interface {
	// SendSync sends msg synchronously, blocking until the broker acknowledges.
	SendSync(ctx context.Context, msg *primitive.Message) (*primitive.SendResult, error)
	// Release releases this layer's own resources, then tears down the layer under
	// it.
	Release() error
}

// rawProducer is the adapter layer and the chain's tail: it injects the W3C
// trace context into the message (from the attempt ctx the layers above handed
// down, so the traceparent carries the executor's span) and makes the
// synchronous send. It owns the producer: Release() is the producer's
// shutdown.
type rawProducer struct{ p rocketmq.Producer }

func (r *rawProducer) SendSync(ctx context.Context, msg *primitive.Message) (*primitive.SendResult, error) {
	injectTraceContext(ctx, msg)
	return r.p.SendSync(ctx, msg)
}

// Release shuts the producer down.
func (r *rawProducer) Release() error {
	return r.p.Shutdown()
}

// governedProducer is the head layer: it names each send — the publish, with
// its topic — and runs it through the client's governance executor (observe →
// rate limit/breaker → fault) over the raw adapter. The executor is the single
// emitter: it opens the span, records the durations and writes the access log
// from the declared operation, retries included. [newGovernedProducer] builds
// it.
type governedProducer struct {
	next        InnerPublisher
	exec        chain.Executor
	prop        traffic.Propagator
	service     string
	retryWrites bool
}

// newGovernedProducer builds the governed head over next.
func newGovernedProducer(next InnerPublisher, exec chain.Executor, prop traffic.Propagator, service string, retryWrites bool) *governedProducer {
	return &governedProducer{next: next, exec: exec, prop: prop, service: service, retryWrites: retryWrites}
}

func (g *governedProducer) SendSync(ctx context.Context, msg *primitive.Message) (*primitive.SendResult, error) {
	// A send is a one-way hand-off to the broker: the producer edge.
	op := chain.MessagingOp(ctx, g.prop, trace.SpanKindProducer, common.System, "send", msg.Topic)
	op.Observe.Log.Tag = common.AccessTag
	// Service is the identity a governance rule matches on; it is the label
	// the connection reports under.
	op.Service = g.service
	// A send is not idempotent: a governance retry sends a second message.
	op.NoRetry = !g.retryWrites
	return chain.Run(ctx, g.exec, op, func(callCtx context.Context, _ chain.Peer) (*primitive.SendResult, error) {
		return g.next.SendSync(callCtx, msg)
	})
}

// Release tears down the layer under it, then closes the executor this layer
// owns.
func (g *governedProducer) Release() error {
	err := g.next.Release()
	_ = g.exec.Close()
	return err
}
