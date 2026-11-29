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

package StarterMQTT

import (
	"context"
	"time"

	"github.com/eclipse/paho.golang/autopaho"
	"github.com/eclipse/paho.golang/paho"
	"go-spring.org/cloud/governance"
	"go-spring.org/cloud/governance/capability/label"
	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	"go-spring.org/cloud/messaging"
	"go-spring.org/cloud/traffic"
	"go-spring.org/spring/gs"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/trace"
)

// Publisher sends envelopes to topics chosen per call through its governed
// connection. autopaho creates the ConnectionManager once and hands back the
// SAME pointer on every (re)connect — it is the paho client inside the manager
// that is replaced — so holding it directly is enough; the outbound observer,
// the traffic convention and the disconnect are the publisher's own.
type Publisher struct {
	cm      *autopaho.ConnectionManager
	prop    traffic.Propagator
	exec    chain.Executor
	service string
	publish messaging.PublishFunc
}

// newPublisher assembles one outbound instance and waits for its first
// connection.
func newPublisher(ctx *gs.ContextProvider, name string, c PublisherConfig, d Driver, runtime *governance.Runtime) (*Publisher, error) {
	conn, err := d.CreatePublisher(ctx.Context, name, c.ConnConfig, runtime)
	if err != nil {
		return nil, err
	}
	serviceLabel := label.ServiceLabel("mqtt", c.Broker)
	p := &Publisher{
		cm:      conn,
		prop:    runtime.Traffic,
		exec:    runtime.ExecutorFor("mqtt", serviceLabel, nil, c.Governance),
		service: serviceLabel,
	}
	p.publish = messaging.PublishChain(p.publishMessage,
		messaging.EnsureID, messaging.LoadTest(p.prop), p.govern)
	return p, nil
}

// Publish sends msg to topic at the default QoS through the publish chain.
func (p *Publisher) Publish(ctx context.Context, topic string, msg *messaging.Message) error {
	return p.publish(ctx, topic, msg)
}

// govern is the publish-chain layer that declares the publish and runs the
// rest of the chain under the publisher's resilience executor. The declaration
// is what the executor emits from; on a rejection (rate limit, open circuit,
// injected fault) the returned error is a resilience sentinel and the terminal
// is never reached.
func (p *Publisher) govern(next messaging.PublishFunc) messaging.PublishFunc {
	return func(ctx context.Context, topic string, msg *messaging.Message) error {
		// A publish is a one-way hand-off to the broker: the producer edge.
		op := chain.MessagingOp(ctx, p.prop, trace.SpanKindProducer, mqttSystem, "send", topic)
		op.Observe.Log.Tag = accessTag
		// Service is the identity a governance rule matches on.
		op.Service = p.service
		_, err := chain.Run(ctx, p.exec, op, func(attemptCtx context.Context, _ chain.Peer) (struct{}, error) {
			return struct{}{}, next(attemptCtx, topic, msg)
		})
		return err
	}
}

// publishMessage is the publish chain's terminal: it encodes the envelope into
// an MQTT 5 publish and hands it to the connection on the attempt ctx the
// governance layer passed down (the W3C trace context rides that span).
func (p *Publisher) publishMessage(ctx context.Context, topic string, msg *messaging.Message) error {
	pub := toPublish(topic, msg)
	if pub.Properties == nil {
		pub.Properties = &paho.PublishProperties{}
	}
	otel.GetTextMapPropagator().Inject(ctx, userCarrier{pub.Properties})
	if p.cm == nil {
		return errNotConnected
	}
	_, err := p.cm.Publish(ctx, pub)
	return err
}

// Close disconnects the connection. It is the bean destroy method.
func (p *Publisher) Close() error {
	if p.cm == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	return p.cm.Disconnect(ctx)
}
