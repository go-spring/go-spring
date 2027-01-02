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
// ${spring.messaging.consumer.<name>} entry, over its own MQTT connection. It
// owns the subscription registry the connection restores on every reconnect,
// subscribes every configured topic (joining an MQTT shared subscription when a
// group is set) and delivers to the single application handler tagged with the
// topic.

package StarterMQTTConsumer

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/eclipse/paho.golang/autopaho"
	"github.com/eclipse/paho.golang/paho"
	"go-spring.org/cloud/governance/dataplane/inbound"
	inboundobserve "go-spring.org/cloud/governance/dataplane/inbound/observe"
	"go-spring.org/cloud/messaging"
	"go-spring.org/cloud/traffic"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	"go-spring.org/starter-mqtt/common"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/goutil"
	"go.opentelemetry.io/otel"
)

// subscribeTimeout bounds one SUBSCRIBE or UNSUBSCRIBE round trip. paho gives
// up on a missing ack at its own packet timeout; this cancels the waiting
// caller on the same bound.
const subscribeTimeout = 10 * time.Second

// mqttManager is the slice of *autopaho.ConnectionManager the consumer uses:
// subscriptions, reconnect waiting and disconnect.
type mqttManager interface {
	AwaitConnection(ctx context.Context) error
	Subscribe(ctx context.Context, s *paho.Subscribe) (*paho.Suback, error)
	Unsubscribe(ctx context.Context, u *paho.Unsubscribe) (*paho.Unsuback, error)
	Disconnect(ctx context.Context) error
}

// ConsumerConn is the inbound half's connection: the current autopaho manager,
// the delivery route and the reconnect restore. autopaho fixes the connection's
// callbacks at construction, so this type carries them and the consumer installs
// its handlers into it at construction.
type ConsumerConn struct {
	mu sync.Mutex
	cm mqttManager

	// route hands one delivered publish to the consumer; return false for a
	// topic this connection does not handle.
	route func(topic string, p *paho.Publish) bool

	// onReconnect restores the consumer's subscriptions after a (re)connect.
	onReconnect func(ctx context.Context)

	// restoreCtx is the lifetime of the restores that reconnects trigger: it
	// outlives the constructor ctx, and Close cancels it.
	restoreCtx    context.Context
	restoreCancel context.CancelFunc
}

// newConsumerConn builds the connection half. Reconnects happen long after
// construction, so the restore gets a ctx of its own here.
func newConsumerConn(ctx context.Context) *ConsumerConn {
	c := &ConsumerConn{}
	c.restoreCtx, c.restoreCancel = context.WithCancel(context.WithoutCancel(ctx))
	return c
}

func (c *ConsumerConn) setConn(cm mqttManager) {
	c.mu.Lock()
	c.cm = cm
	c.mu.Unlock()
}

// manager returns the current connection manager, or nil before the first
// connection.
func (c *ConsumerConn) manager() mqttManager {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.cm
}

// setHandlers installs the consumer-side callbacks: delivery routing and the
// restore run on every reconnect. It is called once, at consumer construction.
func (c *ConsumerConn) setHandlers(route func(topic string, p *paho.Publish) bool, onReconnect func(ctx context.Context)) {
	c.mu.Lock()
	c.route = route
	c.onReconnect = onReconnect
	c.mu.Unlock()
}

// Close disconnects the connection, bounding the disconnect with the caller's
// ctx plus the fixed one-second teardown timeout. A restore still waiting for
// its SUBACK is released first, so nothing subscribes on a connection that is
// going away.
func (c *ConsumerConn) Close(ctx context.Context) error {
	c.restoreCancel()
	m := c.manager()
	dctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	return m.Disconnect(dctx)
}

// onDelivery is the connection's inbound router: autopaho hands it every message
// the broker delivers (its OnPublishReceived callback), and it passes the packet
// to the consumer. It reports false when no consumer handler is attached.
func (c *ConsumerConn) onDelivery(pr paho.PublishReceived) (bool, error) {
	p := pr.Packet
	if p == nil {
		return false, nil
	}
	c.mu.Lock()
	route := c.route
	c.mu.Unlock()
	if route == nil {
		return false, nil
	}
	return route(p.Topic, p), nil
}

// reconnected runs the consumer's restore hook. autopaho calls it from
// OnConnectionUp on every (re)connect, on its connection loop, which that
// callback must not block: autopaho's Disconnect waits for the loop to exit,
// so a SUBSCRIBE waited for in here would hold the disconnect until the broker
// answers. The hook only hands the restore to a goroutine of its own, bounded
// by subscribeTimeout and cancelled by [ConsumerConn.Close].
func (c *ConsumerConn) reconnected() {
	c.mu.Lock()
	fn := c.onReconnect
	c.mu.Unlock()
	if fn == nil {
		return
	}
	goutil.Go(c.restoreCtx, func(ctx context.Context) {
		ctx, cancel := context.WithTimeout(ctx, subscribeTimeout)
		defer cancel()
		fn(ctx)
	}, goutil.InheritCancel)
}

// Consumer is the inbound server bean. The connection carries the current
// manager and the callbacks; the subscription registry, delivery routing and
// the inbound governance handle are the consumer's own.
type Consumer struct {
	*ConsumerConn

	// inb is the INBOUND governance handle every delivered message runs
	// through: observe → admission (rate limit / bulkhead / fault) → handler.
	inb     *inbound.Inbound
	prop    traffic.Propagator
	topics  []string
	group   string
	handler messaging.Handler

	// subs maps a delivered topic to the string SUBSCRIBE uses for it:
	// "$share/<group>/<topic>" for a shared subscription, the topic itself
	// otherwise. The connection restores it after every reconnect.
	mu         sync.Mutex
	subs       map[string]string
	subscribed []string
	cancel     context.CancelFunc
	loopCtx    context.Context
	once       sync.Once
	stopErr    error
}

// NewConsumer assembles one inbound instance and waits for its first connection.
func NewConsumer(ctx context.Context, name string, c ConsumerConfig, d Driver, handler messaging.Handler, runtime *inbound.Runtime, mw messaging.Middleware) (*Consumer, error) {
	conn, err := d.CreateConsumer(ctx, name, c.ConnConfig, runtime)
	if err != nil {
		return nil, err
	}
	// The driver only constructs; the startup probe belongs to this bean's
	// construction path, after the connection is complete.
	if err := common.Probe(ctx, conn.manager(), c.ConnConfig); err != nil {
		return nil, err
	}
	inb, err := runtime.InboundFor(common.System, common.ServiceLabel(c.Broker))
	if err != nil {
		_ = conn.Close(ctx)
		return nil, err
	}
	cons := &Consumer{
		ConsumerConn: conn,
		inb:          inb,
		prop:         runtime.Traffic,
		topics:       append([]string(nil), c.Topics...),
		group:        c.Group,
		handler:      messaging.Recover(messaging.Wrap(handler, mw)),
	}
	// The connection routes every delivery back here and asks for the
	// subscription restore on every reconnect: this is the only consumer on it.
	conn.setHandlers(cons.route, cons.resubscribe)
	return cons, nil
}

// Run subscribes every topic after the application signals readiness, then
// blocks until ctx is cancelled or Stop is called. Run only starts the loops and blocks; teardown belongs to
// [Consumer.Stop]. It implements [gs.Server].
func (c *Consumer) Run(ctx context.Context, sig gs.ReadySignal) error {
	loopCtx, cancel := context.WithCancel(ctx)
	c.mu.Lock()
	c.cancel = cancel
	c.loopCtx = loopCtx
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
		sharedTopic := sharedTopicOf(topic, c.group)
		if err := c.addSubscription(loopCtx, topic, sharedTopic); err != nil {
			// With ping off, construction does not wait for the broker, so the
			// first subscription may find the asynchronous connection still
			// down. Wait for it instead of failing the server: a broker that is
			// not up yet must not abort startup.
			if errors.Is(err, autopaho.ConnectionDownError) {
				err = c.subscribeWhenConnected(loopCtx, topic, sharedTopic)
			}
			if err != nil {
				return errutil.Explain(err, "mqtt: subscribe %q", topic)
			}
		}
		if loopCtx.Err() != nil {
			_ = c.removeSubscription(context.WithoutCancel(loopCtx), topic)
			return nil
		}
	}
	log.Info(ctx, log.TagAppDef, "mqtt consumer started", log.String("group", c.group), log.Strings("topics", c.topics))

	<-loopCtx.Done()
	return nil
}

// Ping reports whether the broker is reachable, through the underlying
// connection. It is the capability the instance's health indicator probes.
func (c *Consumer) Ping(ctx context.Context) error {
	m := c.manager()
	timeout := time.Second
	if deadline, ok := ctx.Deadline(); ok {
		timeout = time.Until(deadline)
		if timeout <= 0 {
			return ctx.Err()
		}
	}
	waitCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	return m.AwaitConnection(waitCtx)
}

// subscribeWhenConnected waits for the connection to come up and then
// subscribes, bounded by ctx (the application's run context). It is the
// counterpart of an asynchronous first connection: ping off must not fail the
// server just because the broker is not up yet.
func (c *Consumer) subscribeWhenConnected(ctx context.Context, topic, sharedTopic string) error {
	for {
		m := c.manager()
		if err := m.AwaitConnection(ctx); err != nil {
			return err
		}
		err := c.addSubscription(ctx, topic, sharedTopic)
		if err == nil {
			return nil
		}
		if !errors.Is(err, autopaho.ConnectionDownError) {
			return err
		}
		// The connection dropped between AwaitConnection and Subscribe; wait
		// for the next one instead of spinning.
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// sharedTopicOf returns the string SUBSCRIBE uses for topic: an MQTT 5 shared
// subscription ("$share/<group>/<topic>") when group is set, the topic itself
// otherwise. The group is bound without '/' by the Config's expr tag. The
// registry is keyed by the delivered topic, so only the SUBSCRIBE string
// carries the prefix.
func sharedTopicOf(topic, group string) string {
	if group == "" {
		return topic
	}
	return "$share/" + group + "/" + topic
}

// addSubscription subscribes to sharedTopic and records it, so a reconnect can
// restore it. Subscribing twice is a no-op.
func (c *Consumer) addSubscription(ctx context.Context, topic, sharedTopic string) error {
	c.mu.Lock()
	if _, ok := c.subs[topic]; ok {
		c.mu.Unlock()
		return nil
	}
	if c.subs == nil {
		c.subs = make(map[string]string)
	}
	c.subs[topic] = sharedTopic
	c.subscribed = append(c.subscribed, topic)
	c.mu.Unlock()

	m := c.manager()
	ctx, cancel := context.WithTimeout(ctx, subscribeTimeout)
	defer cancel()
	if _, err := m.Subscribe(ctx, &paho.Subscribe{
		Subscriptions: []paho.SubscribeOptions{{Topic: sharedTopic, QoS: common.DefaultQoS}},
	}); err != nil {
		c.forgetSubscription(topic)
		return errutil.Explain(err, "mqtt: subscribe to %q failed", sharedTopic)
	}
	return nil
}

// removeSubscription unsubscribes topic and forgets it.
func (c *Consumer) removeSubscription(ctx context.Context, topic string) error {
	c.mu.Lock()
	sharedTopic, ok := c.subs[topic]
	if ok {
		delete(c.subs, topic)
	}
	c.mu.Unlock()
	if !ok {
		return nil
	}
	m := c.manager()
	ctx, cancel := context.WithTimeout(ctx, subscribeTimeout)
	defer cancel()
	_, err := m.Unsubscribe(ctx, &paho.Unsubscribe{Topics: []string{sharedTopic}})
	return err
}

// forgetSubscription drops topic without talking to the broker (subscribe
// failed or there is no connection yet).
func (c *Consumer) forgetSubscription(topic string) {
	c.mu.Lock()
	delete(c.subs, topic)
	kept := c.subscribed[:0]
	for _, t := range c.subscribed {
		if t != topic {
			kept = append(kept, t)
		}
	}
	c.subscribed = kept
	c.mu.Unlock()
}

// resubscribe re-establishes every live subscription after a reconnect. MQTT
// sessions without persistence lose subscriptions on a new network connection,
// and autopaho reconnects underneath us, so the consumer owns the restore. The
// connection calls it through the hook installed at construction.
func (c *Consumer) resubscribe(ctx context.Context) {
	c.mu.Lock()
	topics := make([]string, 0, len(c.subs))
	for _, sharedTopic := range c.subs {
		topics = append(topics, sharedTopic)
	}
	c.mu.Unlock()
	if len(topics) == 0 {
		return
	}
	m := c.manager()
	subs := make([]paho.SubscribeOptions, 0, len(topics))
	for _, t := range topics {
		subs = append(subs, paho.SubscribeOptions{Topic: t, QoS: common.DefaultQoS})
	}
	if _, err := m.Subscribe(ctx, &paho.Subscribe{Subscriptions: subs}); err != nil && ctx.Err() == nil {
		// A cancelled restore is Close ending it, not a failure to report.
		log.Warn(ctx, log.TagAppDef, "mqtt: resubscribe after reconnect failed", log.Err(err))
	}
}

// Stop unsubscribes every topic and disconnects the connection. It is
// idempotent: repeated calls after the first cleanup only return. It
// implements [gs.Server].
func (c *Consumer) Stop(ctx context.Context) error {
	c.close(ctx)
	return c.stopErr
}

// close runs the Stop cleanup: cancel the wait, unsubscribe every topic and
// disconnect the connection. Run only starts and blocks; teardown belongs to Stop.
func (c *Consumer) close(ctx context.Context) {
	c.once.Do(func() {
		c.mu.Lock()
		cancel := c.cancel
		topics := slices.Clone(c.subscribed)
		c.mu.Unlock()
		cancel()
		for _, topic := range topics {
			if err := c.removeSubscription(ctx, topic); err != nil {
				log.Warn(ctx, log.TagAppDef, "mqtt: unsubscribe failed", log.String("topic", topic), log.Err(err))
			}
		}
		c.stopErr = c.ConsumerConn.Close(ctx)
	})
}

// route is the connection's delivery hook: it accepts only the topics this
// consumer subscribes to and hands each publish to the inbound chain.
func (c *Consumer) route(topic string, p *paho.Publish) bool {
	c.mu.Lock()
	_, subscribed := c.subs[topic]
	c.mu.Unlock()
	if !subscribed {
		return false
	}
	c.deliver(topic, p)
	return true
}

// deliver runs one delivered publish through the inbound chain: extract the
// upstream trace and the load-test marker, declare the consume, then hand the
// envelope to the application handler. MQTT has no application-level nack — the
// transport ack is already sent — so a handler failure is logged rather than
// redelivered.
func (c *Consumer) deliver(topic string, p *paho.Publish) {
	msg := fromPublish(p)
	c.mu.Lock()
	rootCtx := c.loopCtx
	c.mu.Unlock()
	msgCtx := otel.GetTextMapPropagator().Extract(rootCtx, common.NewUserCarrier(p.Properties))
	msgCtx = c.prop.Extract(msgCtx, common.NewUserCarrier(p.Properties))
	err := inbound.Chain(
		func(attemptCtx context.Context) error {
			return c.handler.Handle(attemptCtx, topic, msg)
		},
		c.inboundMiddleware(topic),
	)(msgCtx)
	if err != nil {
		var ref *inbound.Refusal
		if errors.As(err, &ref) {
			// A governance refusal is not a handler failure. MQTT already
			// transport-acked the publish and has no application-level nack, so
			// the message is dropped — say so rather than reporting a handler bug.
			log.Warn(msgCtx, log.TagAppDef, "mqtt consume refused by governance, message dropped",
				log.String("topic", topic), log.String("verdict", ref.Verdict().String()))
			return
		}
		log.Error(msgCtx, log.TagAppDef, err, "mqtt driver handler failed", log.String("topic", topic))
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

// fromPublish builds a messaging.Message from a delivered MQTT 5 publish: user
// properties become headers, and the reserved key property is lifted back into
// Message.Key.
func fromPublish(p *paho.Publish) *messaging.Message {
	m := &messaging.Message{Payload: p.Payload}
	if p.Properties == nil || len(p.Properties.User) == 0 {
		return m
	}
	headers := make(map[string]string, len(p.Properties.User))
	for _, kv := range p.Properties.User {
		headers[kv.Key] = kv.Value
	}
	if key, ok := headers[common.HeaderMsgKey]; ok {
		m.Key = key
		delete(headers, common.HeaderMsgKey)
	}
	m.Headers = headers
	return m
}
