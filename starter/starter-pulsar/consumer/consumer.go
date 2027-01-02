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
// ${spring.messaging.consumer.<name>} entry. It subscribes every configured
// topic under the shared subscription name and delivers to the single
// application handler tagged with the topic it came from.

package StarterPulsarConsumer

import (
	"context"
	"errors"
	"sync"

	"github.com/apache/pulsar-client-go/pulsar"
	"go-spring.org/cloud/governance/dataplane/inbound"
	inboundobserve "go-spring.org/cloud/governance/dataplane/inbound/observe"
	"go-spring.org/cloud/messaging"
	"go-spring.org/cloud/propagate"
	"go-spring.org/cloud/traffic"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	"go-spring.org/starter-pulsar/common"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/goutil"
)

// Consumer is the inbound server bean: one client, one consumer per topic
// under the shared subscription name, delivering to the single application
// handler tagged with the topic. The inbound handle the deliveries run through
// is the consumer's own.
type Consumer struct {
	cl      pulsar.Client
	inb     *inbound.Inbound
	group   string
	topics  []string
	prop    traffic.Propagator
	handler messaging.Handler

	// healthCheckTopic is the topic the runtime health probe looks up.
	healthCheckTopic string

	mu        sync.Mutex
	consumers []pulsar.Consumer
	cancel    context.CancelFunc
	wg        sync.WaitGroup
	stopOnce  sync.Once
}

// NewConsumer assembles one inbound instance: the client (via the optional
// Driver bean), the opt-in startup probe and the inbound handle.
func NewConsumer(ctx context.Context, name string, c ConsumerConfig, d Driver, handler messaging.Handler, runtime *inbound.Runtime, mw messaging.Middleware) (*Consumer, error) {
	cl, err := d.CreateConsumerClient(ctx, name, c, runtime)
	if err != nil {
		return nil, err
	}
	// The driver only constructs; the startup probe belongs to this bean's
	// construction path, after the client is complete.
	if err := common.Probe(ctx, name, cl, c.ConnConfig); err != nil {
		return nil, err
	}
	// The inbound handle belongs to the consumer: a delivered message is a
	// server request, so it runs observe → admission → handler.
	inb, err := runtime.InboundFor(common.System, common.ServiceLabel(c.URL))
	if err != nil {
		cl.Close()
		return nil, err
	}
	return &Consumer{
		cl:               cl,
		inb:              inb,
		group:            c.Group,
		topics:           append([]string(nil), c.Topics...),
		prop:             runtime.Traffic,
		handler:          messaging.Recover(messaging.Wrap(handler, mw)),
		healthCheckTopic: c.HealthCheckTopic,
	}, nil
}

// Run subscribes every topic after the application signals readiness and runs
// one receive loop per topic until ctx is cancelled or Stop is called. Both
// exits run the same once-guarded cleanup. It implements [gs.Server].
func (c *Consumer) Run(ctx context.Context, sig gs.ReadySignal) error {
	loopCtx, cancel := context.WithCancel(ctx)
	c.mu.Lock()
	c.cancel = cancel
	c.mu.Unlock()
	defer cancel()

	<-sig.TriggerAndWait()
	if loopCtx.Err() != nil {
		return nil
	}
	for _, topic := range c.topics {
		if loopCtx.Err() != nil {
			return nil
		}
		pc, err := c.cl.Subscribe(pulsar.ConsumerOptions{
			Topic:            topic,
			SubscriptionName: c.group,
			Type:             pulsar.Shared,
		})
		if err != nil {
			return errutil.Explain(err, "pulsar: subscribe %q", topic)
		}
		c.mu.Lock()
		if loopCtx.Err() != nil {
			c.mu.Unlock()
			pc.Close()
			return nil
		}
		c.wg.Add(1)
		c.consumers = append(c.consumers, pc)
		c.mu.Unlock()
		goutil.Go(loopCtx, func(ctx context.Context) { c.receiveLoop(loopCtx, topic, pc) }, goutil.InheritCancel)
	}
	log.Info(ctx, log.TagAppDef, "pulsar consumer started", log.String("group", c.group), log.Strings("topics", c.topics))

	<-loopCtx.Done()
	return nil
}

// receiveLoop drains one consumer until loopCtx ends: a handler error (or a
// governance refusal) nacks so Pulsar redelivers; success acks.
func (c *Consumer) receiveLoop(loopCtx context.Context, topic string, pc pulsar.Consumer) {
	defer c.wg.Done()
	for loopCtx.Err() == nil {
		msg, err := pc.Receive(loopCtx)
		if err != nil {
			if loopCtx.Err() != nil {
				return
			}
			log.Error(loopCtx, log.TagAppDef, err, "pulsar consumer receive failed")
			continue
		}
		msgCtx := c.prop.Extract(loopCtx, propagate.StringMap(msg.Properties()))
		msgCtx = common.ExtractTraceContext(msgCtx, msg.Properties())
		herr := inbound.Chain(
			func(processCtx context.Context) error {
				return c.handler.Handle(processCtx, topic, common.FromPulsarMsg(msg))
			},
			c.inboundMiddleware(topic),
		)(msgCtx)
		if herr != nil {
			var ref *inbound.Refusal
			if errors.As(herr, &ref) {
				log.Warn(msgCtx, log.TagAppDef, "pulsar consume refused by governance, retrying later",
					log.String("topic", msg.Topic()), log.String("verdict", ref.Verdict().String()))
				pc.Nack(msg)
				continue
			}
			log.Error(msgCtx, log.TagAppDef, herr, "pulsar consumer handler failed", log.String("topic", msg.Topic()))
			pc.Nack(msg)
		} else if err := pc.Ack(msg); err != nil {
			log.Warn(msgCtx, log.TagAppDef, "pulsar: ack failed, message may be redelivered", log.String("topic", msg.Topic()), log.Err(err))
		}
	}
}

// inboundMiddleware runs one delivery through the consumer's inbound handle:
// observe → admission → next. It is the single layer in the consume chain.
func (c *Consumer) inboundMiddleware(topic string) inbound.Middleware {
	return func(next inbound.Handler) inbound.Handler {
		return func(ctx context.Context) error {
			// A delivery is the handling of one message: the consumer edge.
			op := inboundobserve.MessagingServerOp(ctx, c.prop, common.System, "process", topic)
			op.Observe.Log.Tag = common.AccessTag
			return c.inb.Run(ctx, op, next)
		}
	}
}

// Ping reports whether the broker is reachable, through a metadata lookup of
// the configured health-check topic. It is the capability the instance's health
// indicator probes.
func (c *Consumer) Ping(ctx context.Context) error {
	return common.Ping(ctx, c.cl, c.healthCheckTopic)
}

// Stop cancels the receive loops, waits for them, closes every consumer and the
// client. It is idempotent: repeated calls after the first cleanup only return.
// It implements [gs.Server].
func (c *Consumer) Stop(context.Context) error {
	c.close()
	return nil
}

// close runs the Stop cleanup: cancel the loops, wait for them, then close
// every consumer and the client. Run only starts and blocks; teardown belongs
// to Stop.
func (c *Consumer) close() {
	c.stopOnce.Do(func() {
		c.mu.Lock()
		cancel := c.cancel
		c.mu.Unlock()
		cancel()
		c.wg.Wait()
		c.mu.Lock()
		consumers := c.consumers
		c.consumers = nil
		c.mu.Unlock()
		for _, pc := range consumers {
			pc.Close()
		}
		c.cl.Close()
	})
}
