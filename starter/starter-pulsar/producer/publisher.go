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
// ${spring.messaging.publisher.<name>} entry. Pulsar binds a producer to one
// topic, so one producer is created lazily per topic and cached.

package StarterPulsarProducer

import (
	"context"
	"sync"

	"github.com/apache/pulsar-client-go/pulsar"
	"go-spring.org/cloud/governance/dataplane/outbound"
	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
	"go-spring.org/cloud/messaging"
	"go-spring.org/cloud/traffic"
	"go-spring.org/starter-pulsar/common"
	"go-spring.org/stdlib/errutil"
	"go.opentelemetry.io/otel/trace"
)

// Publisher produces envelopes to topics chosen per call. Pulsar binds a
// producer to one topic, so one producer is created lazily per topic and
// cached; Close releases them all and the client. The outbound executor and
// the service label it reports under are the publisher's own.
type Publisher struct {
	cl          pulsar.Client
	prop        traffic.Propagator
	exec        chain.Executor
	service     string
	retryWrites bool

	// healthCheckTopic is the topic the runtime health probe looks up.
	healthCheckTopic string

	mu        sync.Mutex
	producers map[string]pulsar.Producer

	// publish is the full publish chain: the shared prepare layers over the
	// encode-and-send terminal.
	publish messaging.PublishFunc

	closeOnce sync.Once
}

// NewPublisher assembles one outbound instance: the client (via the optional
// Driver bean) and the outbound executor, attached HERE at the direction bean
// so the client stays direction-neutral.
func NewPublisher(ctx context.Context, name string, c PublisherConfig, d Driver, runtime *outbound.Runtime) (*Publisher, error) {
	cl, err := d.CreateProducerClient(ctx, name, c, runtime)
	if err != nil {
		return nil, err
	}
	// The driver only constructs; the startup probe belongs to this bean's
	// construction path, after the client is complete.
	if err := common.Probe(ctx, name, cl, c.ConnConfig); err != nil {
		return nil, err
	}
	serviceLabel := common.ServiceLabel(c.URL)
	p := &Publisher{
		cl:               cl,
		prop:             runtime.Traffic,
		exec:             runtime.ExecutorFor(common.System, serviceLabel, nil, resilience.TimeoutRetry{Retry: c.Retry, Timeout: c.Timeout}),
		service:          serviceLabel,
		retryWrites:      c.RetryWrites,
		healthCheckTopic: c.HealthCheckTopic,
	}
	p.publish = messaging.PublishChain(p.send,
		messaging.EnsureID, messaging.LoadTest(p.prop), p.govern)
	return p, nil
}

// govern is the publish-chain layer that declares the publish and runs the
// rest of the chain under the publisher's resilience executor. The declaration
// (topic as Detail, direction and system as Attrs) is what the executor emits
// from: it opens the span, records the durations — retries included — and
// writes the access log. On a rejection (rate limit, open circuit, injected
// fault) the returned error is a resilience sentinel and the terminal is never
// reached.
//
// pulsar-client-go's ProducerInterceptor is observe-only (it cannot reject or
// replace a send), so this layer is the only place a policy can stop a send at.
func (p *Publisher) govern(next messaging.PublishFunc) messaging.PublishFunc {
	return func(ctx context.Context, topic string, msg *messaging.Message) error {
		// A send is a one-way hand-off to the broker: the producer edge.
		op := chain.MessagingOp(ctx, p.prop, trace.SpanKindProducer, common.System, "send", topic)
		op.Observe.Log.Tag = common.AccessTag
		// Service is the identity a governance rule matches on.
		op.Service = p.service
		// A publish is not idempotent: a governance retry sends a second message.
		op.NoRetry = !p.retryWrites
		_, err := chain.Run(ctx, p.exec, op, func(attemptCtx context.Context, _ chain.Peer) (struct{}, error) {
			return struct{}{}, next(attemptCtx, topic, msg)
		})
		return err
	}
}

// send is the publish chain's terminal: it resolves the topic's producer,
// encodes the envelope and sends it on the attempt ctx the governance layer
// handed down (the W3C trace context rides that span).
func (p *Publisher) send(ctx context.Context, topic string, msg *messaging.Message) error {
	pr, err := p.producer(topic)
	if err != nil {
		return errutil.Explain(err, "pulsar: create producer for %q", topic)
	}
	pm := &pulsar.ProducerMessage{Payload: msg.Payload, Properties: msg.Headers}
	if msg.Key != "" {
		pm.Key = msg.Key
	}
	common.InjectTraceContext(ctx, pm)
	_, err = pr.Send(ctx, pm)
	return err
}

// producer returns the (lazily created) producer for topic.
func (p *Publisher) producer(topic string) (pulsar.Producer, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if pr, ok := p.producers[topic]; ok {
		return pr, nil
	}
	pr, err := p.cl.CreateProducer(pulsar.ProducerOptions{Topic: topic})
	if err != nil {
		return nil, err
	}
	if p.producers == nil {
		p.producers = make(map[string]pulsar.Producer)
	}
	p.producers[topic] = pr
	return pr, nil
}

// Publish sends msg to topic through the publish chain.
func (p *Publisher) Publish(ctx context.Context, topic string, msg *messaging.Message) error {
	return p.publish(ctx, topic, msg)
}

// Ping reports whether the broker is reachable, through a metadata lookup of
// the configured health-check topic. It is the capability the instance's health
// indicator probes.
func (p *Publisher) Ping(ctx context.Context) error {
	return common.Ping(ctx, p.cl, p.healthCheckTopic)
}

// Close releases every producer, the client and the governance executor. It
// is idempotent: repeated calls return without releasing anything again.
func (p *Publisher) Close() error {
	p.closeOnce.Do(func() {
		p.mu.Lock()
		for _, pr := range p.producers {
			pr.Close() // pulsar Producer.Close has no error return
		}
		p.producers = nil
		p.mu.Unlock()
		p.cl.Close()
		_ = p.exec.Close()
	})
	return nil
}
