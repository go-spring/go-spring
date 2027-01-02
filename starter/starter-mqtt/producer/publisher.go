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
// ${spring.messaging.publisher.<name>} entry, over its own MQTT connection.
// topic (a topic) is chosen per call.

package StarterMQTTProducer

import (
	"context"
	"sync"
	"time"

	"github.com/eclipse/paho.golang/autopaho"
	"github.com/eclipse/paho.golang/paho"
	"go-spring.org/cloud/governance/dataplane/outbound"
	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
	"go-spring.org/cloud/messaging"
	"go-spring.org/cloud/traffic"
	"go-spring.org/log"
	"go-spring.org/starter-mqtt/common"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/trace"
)

// Publisher sends envelopes to topics chosen per call through its governed
// connection. autopaho creates the ConnectionManager once and hands back the
// SAME pointer on every (re)connect — it is the paho client inside the manager
// that is replaced — so holding it directly is enough; the outbound observer,
// the traffic convention and the disconnect are the publisher's own.
type Publisher struct {
	cm   *autopaho.ConnectionManager
	prop traffic.Propagator
	// chain is the publish chain: identity over governance over the raw
	// adapter. Reorganize it with [Publisher.SetPublishWrapper]; build-time
	// only.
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

// NewPublisher assembles one outbound instance and waits for its first
// connection.
func NewPublisher(ctx context.Context, name string, c PublisherConfig, d Driver, runtime *outbound.Runtime) (*Publisher, error) {
	conn, err := d.CreatePublisher(ctx, name, c.ConnConfig, runtime)
	if err != nil {
		return nil, err
	}
	// The driver only constructs; the startup probe belongs to this bean's
	// construction path, after the connection is complete.
	if err := common.Probe(ctx, conn, c.ConnConfig); err != nil {
		return nil, err
	}
	serviceLabel := common.ServiceLabel(c.Broker)
	p := &Publisher{
		cm:   conn,
		prop: runtime.Traffic,
		chain: newGovernedPublisher(newRawPublisher(conn),
			runtime.ExecutorFor(common.System, serviceLabel, nil, resilience.TimeoutRetry{Retry: c.Governance.Retry, Timeout: c.Governance.Timeout}), serviceLabel, runtime.Traffic, c.RetryWrites),
	}
	p.publish = messaging.PublishChain(p.publishMessage,
		messaging.EnsureID, messaging.LoadTest(p.prop))
	return p, nil
}

// Publish sends msg to topic at the default QoS through the publish chain.
func (p *Publisher) Publish(ctx context.Context, topic string, msg *messaging.Message) error {
	return p.publish(ctx, topic, msg)
}

// Ping reports whether the broker is reachable, through the underlying
// connection. It is the capability the instance's health indicator probes.
func (p *Publisher) Ping(ctx context.Context) error { return common.Ping(ctx, p.cm) }

// publishMessage is the publish chain's terminal: it hands the envelope to the
// current chain head (governance over the raw adapter).
func (p *Publisher) publishMessage(ctx context.Context, topic string, msg *messaging.Message) error {
	return p.chain.Publish(ctx, topic, msg)
}

// InnerPublisher is the seam every publish runs through, one chain per
// publisher. The MQTT SDK offers no reject-capable middleware, so this
// interface is the ONLY way to modify what happens under the publish chain.
// Install a custom layer with [Publisher.SetPublishWrapper].
type InnerPublisher interface {
	// Publish sends msg to topic.
	Publish(ctx context.Context, topic string, msg *messaging.Message) error
	// Release releases this layer's own resources, then tears down the layer under
	// it.
	Release() error
}

// rawPublisher is the adapter layer at the tail: it encodes the envelope into
// an MQTT 5 publish and hands it to the connection on the attempt ctx the
// layers above passed down (the W3C trace context rides that span).
type rawPublisher struct{ cm *autopaho.ConnectionManager }

func newRawPublisher(cm *autopaho.ConnectionManager) *rawPublisher { return &rawPublisher{cm: cm} }

// Release is the protocol's pass-through: the connection is disconnected by
// [Publisher.Close], not the chain.
func (r *rawPublisher) Release() error { return nil }

func (r *rawPublisher) Publish(ctx context.Context, topic string, msg *messaging.Message) error {
	pub := toPublish(topic, msg)
	if pub.Properties == nil {
		pub.Properties = &paho.PublishProperties{}
	}
	otel.GetTextMapPropagator().Inject(ctx, common.NewUserCarrier(pub.Properties))
	_, err := r.cm.Publish(ctx, pub)
	return err
}

// governedPublisher is the head layer: it declares the publish and runs the
// rest of the chain under the publisher's resilience executor. The declaration
// is what the executor emits from; on a rejection (rate limit, open circuit,
// injected fault) the returned error is a resilience sentinel and the terminal
// is never reached.
type governedPublisher struct {
	next        InnerPublisher
	exec        chain.Executor
	service     string
	prop        traffic.Propagator
	retryWrites bool
}

func newGovernedPublisher(next InnerPublisher, exec chain.Executor, service string, prop traffic.Propagator, retryWrites bool) *governedPublisher {
	return &governedPublisher{next: next, exec: exec, service: service, prop: prop, retryWrites: retryWrites}
}

func (g *governedPublisher) Publish(ctx context.Context, topic string, msg *messaging.Message) error {
	// A publish is a one-way hand-off to the broker: the producer edge.
	op := chain.MessagingOp(ctx, g.prop, trace.SpanKindProducer, common.System, "send", topic)
	op.Observe.Log.Tag = common.AccessTag
	// Service is the identity a governance rule matches on.
	op.Service = g.service
	// A publish is not idempotent: a governance retry sends a second message.
	op.NoRetry = !g.retryWrites
	_, err := chain.Run(ctx, g.exec, op, func(attemptCtx context.Context, _ chain.Peer) (struct{}, error) {
		return struct{}{}, g.next.Publish(attemptCtx, topic, msg)
	})
	return err
}

// Release tears down the layer under it, then closes the executor this layer owns.
func (g *governedPublisher) Release() error {
	err := g.next.Release()
	_ = g.exec.Close()
	return err
}

// Close releases the chain (its executor) and disconnects the connection. It
// is the bean destroy method.
func (p *Publisher) Close() error {
	p.closeOnce.Do(func() {
		_ = p.chain.Release()
		ctx, cancel := context.WithTimeout(log.RootFields(), time.Second)
		defer cancel()
		p.closeErr = p.cm.Disconnect(ctx)
	})
	return p.closeErr
}

// toPublish encodes an envelope into a paho Publish: the envelope headers and
// the ordering key become user properties, and the driver's default QoS
// applies.
func toPublish(topic string, msg *messaging.Message) *paho.Publish {
	props := &paho.PublishProperties{}
	user := common.NewUserCarrier(props)
	for k, v := range msg.Headers {
		user.Set(k, v)
	}
	if msg.Key != "" {
		user.Set(common.HeaderMsgKey, msg.Key)
	}
	return &paho.Publish{
		Topic:      topic,
		QoS:        common.DefaultQoS,
		Payload:    msg.Payload,
		Properties: props,
	}
}
