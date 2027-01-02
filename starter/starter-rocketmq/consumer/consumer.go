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
// ${spring.messaging.consumer.<name>} entry, over one push consumer created
// through the [Driver] and owned by this bean. It subscribes every configured
// topic and delivers each message to the single application handler, tagged
// with the topic it came from.

package StarterRocketMQConsumer

import (
	"context"
	"errors"
	"sync"

	"github.com/apache/rocketmq-client-go/v2"
	"github.com/apache/rocketmq-client-go/v2/consumer"
	"github.com/apache/rocketmq-client-go/v2/primitive"
	"go-spring.org/cloud/governance/dataplane/inbound"
	inboundobserve "go-spring.org/cloud/governance/dataplane/inbound/observe"
	"go-spring.org/cloud/messaging"
	"go-spring.org/cloud/propagate"
	"go-spring.org/cloud/traffic"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	"go-spring.org/starter-rocketmq/common"
	"go-spring.org/stdlib/errutil"
)

// Consumer is the inbound server bean: one push consumer owned by this bean,
// subscribed to every configured topic and delivering each message to the
// single application handler, tagged with the topic it came from.
type Consumer struct {
	pc rocketmq.PushConsumer

	// cfg is the connection config, held for the runtime Ping probe.
	cfg common.ConnConfig

	// inb is the INBOUND governance handle every delivered message runs
	// through: observe → admission (rate limit / bulkhead / fault) → handler.
	inb     *inbound.Inbound
	group   string
	topics  []string
	prop    traffic.Propagator
	handler messaging.Handler

	mu       sync.Mutex
	cancel   context.CancelFunc
	started  bool
	stopping bool

	// wg counts the batches the SDK callback is still handling; Stop waits
	// for it, the SDK's Shutdown does not.
	wg       sync.WaitGroup
	stopOnce sync.Once
	stopErr  error
}

// NewConsumer assembles one inbound instance: the push consumer (unstarted
// until Run) via the optional Driver bean, then the inbound handle over the
// connection's service label.
func NewConsumer(ctx context.Context, name string, c ConsumerConfig, d Driver,
	handler messaging.Handler, runtime *inbound.Runtime, mw messaging.Middleware) (*Consumer, error) {

	pc, err := d.CreatePushConsumer(ctx, name, c.ConnConfig, runtime,
		consumer.WithGroupName(c.Group))
	if err != nil {
		return nil, err
	}
	// The startup probe belongs to the direction bean, not the driver: it runs
	// only after the driver has returned the complete client. The push consumer
	// has not been started yet, and its Shutdown panics on an unstarted
	// consumer, so a failure here simply drops the unstarted consumer.
	if err := common.Probe(ctx, c.ConnConfig); err != nil {
		return nil, err
	}
	inb, err := runtime.InboundFor(common.System, common.ServiceLabel(c.NameServers))
	if err != nil {
		return nil, err
	}
	return &Consumer{
		pc:      pc,
		cfg:     c.ConnConfig,
		inb:     inb,
		group:   c.Group,
		topics:  append([]string(nil), c.Topics...),
		prop:    runtime.Traffic,
		handler: messaging.Recover(messaging.Wrap(handler, mw)),
	}, nil
}

// Run subscribes every topic and starts the push consumer after the
// application signals readiness, then blocks until ctx is cancelled or Stop is
// called. Run only starts the loops and blocks; teardown belongs to
// [Consumer.Stop]. It implements [gs.Server].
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
		err := c.pc.Subscribe(topic, consumer.MessageSelector{
			Type:       consumer.TAG,
			Expression: "*",
		}, func(_ context.Context, exts ...*primitive.MessageExt) (consumer.ConsumeResult, error) {
			// The gate and the count sit under one lock with Stop's stopping
			// flag, so a batch is either counted before Stop waits for it or
			// handed back unhandled.
			c.mu.Lock()
			stopping := c.stopping
			if !stopping {
				c.wg.Add(1)
			}
			c.mu.Unlock()
			if stopping {
				return consumer.ConsumeRetryLater, nil
			}
			defer c.wg.Done()
			// Derive from loopCtx, not the SDK callback's ctx: consumer stop
			// owns cancellation of the handler chain.
			return c.handleBatch(loopCtx, topic, exts)
		})
		if err != nil {
			return errutil.Explain(err, "rocketmq: subscribe %q", topic)
		}
	}
	c.mu.Lock()
	if loopCtx.Err() != nil {
		c.mu.Unlock()
		return nil
	}
	err := c.pc.Start()
	if err == nil {
		c.started = true
	}
	c.mu.Unlock()
	if err != nil {
		return errutil.Explain(err, "rocketmq: start push consumer")
	}
	log.Info(ctx, log.TagAppDef, "rocketmq consumer started", log.String("group", c.group), log.Strings("topics", c.topics))

	<-loopCtx.Done()
	return nil
}

// handleBatch runs one batch of delivered messages through the inbound handle
// (observe → admission → handler) and maps the outcome to RocketMQ's verdict.
// loopCtx is the consumer loop's context, so every message derives its ctx from
// the consumer lifecycle (not from the SDK callback's ctx).
func (c *Consumer) handleBatch(loopCtx context.Context, topic string, exts []*primitive.MessageExt) (consumer.ConsumeResult, error) {
	for _, ext := range exts {
		// Extract the load-test marker and continue the producer's W3C trace
		// before declaring the consume. The message runs as a server request.
		msgCtx := c.prop.Extract(loopCtx, propagate.StringMap(ext.GetProperties()))
		msgCtx = extractTraceContext(msgCtx, ext.GetProperties())
		herr := inbound.Chain(
			func(processCtx context.Context) error {
				return c.handler.Handle(processCtx, topic, fromMessageExt(ext))
			},
			c.inboundMiddleware(topic),
		)(msgCtx)
		if herr != nil {
			var ref *inbound.Refusal
			if errors.As(herr, &ref) {
				// A governance refusal is not a handler failure: the message is
				// fine, the instance is not admitting now. Ask the broker to
				// redeliver later instead of treating it as poisoned.
				log.Warn(msgCtx, log.TagAppDef, "rocketmq consume refused by governance, retrying later",
					log.String("topic", ext.Topic), log.String("verdict", ref.Verdict().String()))
			} else {
				log.Error(msgCtx, log.TagAppDef, herr, "rocketmq consumer handler failed", log.String("topic", ext.Topic))
			}
			return consumeResultOf(herr)
		}
	}
	return consumer.ConsumeSuccess, nil
}

// inboundMiddleware runs one delivery through the client's inbound handle:
// observe → admission → next.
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

// Ping reports whether the configured name servers are reachable, through a
// bounded TCP sweep. It is the capability the instance's health indicator
// probes. rocketmq-client-go exposes no liveness call on PushConsumer (the
// interface's GetOffsetDiffMap reads local queues), so the check is address
// reachability, not a broker round trip.
func (c *Consumer) Ping(ctx context.Context) error { return common.Ping(ctx, c.cfg) }

// Stop stops and shuts the push consumer down, then waits for the batches the
// SDK callback is still handling. It is idempotent: repeated calls after the
// first cleanup only return. It implements [gs.Server].
func (c *Consumer) Stop(context.Context) error {
	c.close()
	return c.stopErr
}

// close runs the Stop cleanup: cancel the wait, shut the push consumer down,
// then wait for the handlers in flight. Shutdown is only called when Start
// succeeded, since the SDK panics on an unstarted push consumer. The SDK's
// Shutdown does not wait for the callbacks it has already handed out, and a
// batch delivered after it is handed back for redelivery. Run only starts and
// blocks; teardown belongs to Stop.
func (c *Consumer) close() {
	c.stopOnce.Do(func() {
		c.mu.Lock()
		c.stopping = true
		c.cancel()
		started := c.started
		c.mu.Unlock()
		if started {
			c.stopErr = c.pc.Shutdown()
		}
		c.wg.Wait()
	})
}

// consumeResultOf maps a per-delivery outcome to RocketMQ's verdict. A
// governance refusal and a handler failure both ask for a later redelivery —
// the message must not be lost — but only the handler failure is returned as an
// error, so governance is not reported as a poisoned message.
func consumeResultOf(err error) (consumer.ConsumeResult, error) {
	if err == nil {
		return consumer.ConsumeSuccess, nil
	}
	var ref *inbound.Refusal
	if errors.As(err, &ref) {
		return consumer.ConsumeRetryLater, nil
	}
	return consumer.ConsumeRetryLater, err
}
