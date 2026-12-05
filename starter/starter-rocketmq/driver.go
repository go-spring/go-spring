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

// driver.go is the "construction seam" concept: the Driver interface + the
// bundled DefaultDriver, which owns the generic assembly (the credential-pair
// check, the option assembly, the optional name-server probe and the
// construction logs). It mirrors starter-nats's driver.go with one difference
// forced by the SDK: rocketmq-client-go has no unified client entity — a
// producer and a push consumer are independent objects with their own groups,
// option types and Start/Shutdown lifecycle — so the seam has one factory per
// direction, each returning the complete SDK object the direction bean owns.
//
// The SDK keeps its own logger: rlog's Logger interface carries no caller and
// SetLogger replaces its default logger wholesale, so there is nothing to adapt
// faithfully. Its lines go to the SDK's sink (stderr by default, level from
// ROCKETMQ_GO_LOG_LEVEL) outside go-spring's log pipeline.

package StarterRocketMQ

import (
	"context"
	"net"
	"time"

	"github.com/apache/rocketmq-client-go/v2"
	"github.com/apache/rocketmq-client-go/v2/consumer"
	"github.com/apache/rocketmq-client-go/v2/primitive"
	"github.com/apache/rocketmq-client-go/v2/producer"
	"go-spring.org/cloud/governance"
	"go-spring.org/log"
	"go-spring.org/stdlib/errutil"
)

// Internal producer defaults. The SDK's send timeout and internal retry count
// are implementation details of "publish", not messaging capabilities, so they
// are not configurable.
const (
	producerSendTimeout = 3 * time.Second
	producerSendRetries = 2
)

// Driver interface defines how to create a RocketMQ producer or push consumer.
// It is an OPTIONAL CONTAINER BEAN: a company or umbrella starter may provide
// its own Driver bean (its constructor returns StarterRocketMQ.Driver); when
// none is present, the starter registers the bundled [DefaultDriver] as the
// default Driver bean (OnMissingBean), so the injected parameter is never nil.
// A custom driver is a bean, so it may inject the configuration/beans it needs —
// e.g. company config bound from a properties file at wiring time.
//
// Each factory returns a complete SDK object that the direction bean keeps
// private and owns: CreateProducer returns a started producer, CreatePushConsumer
// returns an unstarted push consumer (the SDK's documented usage is Subscribe
// then Start). opts carry the direction identity the caller knows — the producer
// group / consumer group — and are appended after the driver's own options. They
// are never handed to applications.
//
// center supplies the container's facilities (see [governance.Runtime]); it is
// one object rather than a parameter per capability so this interface — which
// every company driver implements — stays stable as capabilities are added. A
// driver that has no use for one of its authorities simply ignores it.
//
// At most one Driver bean is expected per process; every producer and consumer
// under ${spring.messaging.publisher|consumer} is built through it, and
// per-instance differences are expressed through [PublisherConfig] /
// [ConsumerConfig].
type Driver interface {
	CreateProducer(ctx context.Context, name string, c ConnConfig,
		runtime *governance.Runtime, opts ...producer.Option) (rocketmq.Producer, error)
	CreatePushConsumer(ctx context.Context, name string, c ConnConfig,
		runtime *governance.Runtime, opts ...consumer.Option) (rocketmq.PushConsumer, error)
}

// DefaultDriver is the base driver. It owns the generic assembly — the
// credential-pair check, the option assembly, the optional name-server probe and
// the construction logs — and is meant to be composed, not rewritten: a company
// driver embeds it and calls [DefaultDriver.DialProducer] /
// [DefaultDriver.DialPushConsumer] with its own extra options.
type DefaultDriver struct{}

// ProducerOptions assembles the common producer options from the connection
// config. A custom driver appends its own options after these and calls
// [DefaultDriver.DialProducer]; the caller's per-producer options are appended
// last, so they win on conflict.
func (d DefaultDriver) ProducerOptions(c ConnConfig) []producer.Option {
	opts := []producer.Option{
		producer.WithNameServer(primitive.NamesrvAddr(c.NameServers)),
		producer.WithSendMsgTimeout(producerSendTimeout),
		producer.WithRetry(producerSendRetries),
	}
	if c.InstanceName != "" {
		opts = append(opts, producer.WithInstanceName(c.InstanceName))
	}
	if c.AccessKey != "" {
		opts = append(opts, producer.WithCredentials(primitive.Credentials{AccessKey: c.AccessKey, SecretKey: c.SecretKey}))
	}
	return opts
}

// ConsumerOptions assembles the common push consumer options from the
// connection config. A custom driver appends its own options after these and
// calls [DefaultDriver.DialPushConsumer]; the caller's per-consumer options
// (the group) are appended last, so they win on conflict.
func (d DefaultDriver) ConsumerOptions(c ConnConfig) []consumer.Option {
	opts := []consumer.Option{
		consumer.WithNameServer(primitive.NamesrvAddr(c.NameServers)),
	}
	if c.InstanceName != "" {
		opts = append(opts, consumer.WithInstance(c.InstanceName))
	}
	if c.AccessKey != "" {
		opts = append(opts, consumer.WithCredentials(primitive.Credentials{AccessKey: c.AccessKey, SecretKey: c.SecretKey}))
	}
	return opts
}

// prepare runs the steps shared by both directions before the SDK object is
// built: the construction log, the credential-pair check and the optional
// name-server probe. It returns the log context the success line should carry.
//
// The probe dials the first reachable address with a short timeout: RocketMQ's
// remoting layer connects lazily — a wrong address list would otherwise surface
// only on the first produce/consume — so the ping path verifies TCP reachability
// up front.
func (d DefaultDriver) prepare(ctx context.Context, name string, c ConnConfig) (context.Context, error) {
	cctx := log.WithFields(ctx, log.Strings("name_servers", c.NameServers))
	log.Debug(cctx, log.TagAppDef, "creating rocketmq connection", func() []log.Field {
		return []log.Field{log.String("name", name), log.Bool("ping", c.Ping)}
	})
	if (c.AccessKey == "") != (c.SecretKey == "") {
		return nil, errutil.Explain(nil, "rocketmq access-key and secret-key must be set together (instance %s)", name)
	}
	if c.Ping {
		// One budget for the whole sweep, so N unreachable name servers cost
		// c.PingTimeout once, not 3s each.
		pctx, cancel := context.WithTimeout(cctx, c.PingTimeout)
		defer cancel()
		dialer := net.Dialer{}
		probeErr := errutil.Explain(nil, "empty name server list")
		for _, addr := range c.NameServers {
			conn, err := dialer.DialContext(pctx, "tcp", addr)
			if err == nil {
				_ = conn.Close()
				probeErr = nil
				break
			}
			probeErr = err
		}
		if probeErr != nil {
			log.Error(cctx, log.TagAppDef, probeErr, "rocketmq: ping failed")
			return nil, errutil.Explain(probeErr, "rocketmq name server probe failed on %v", c.NameServers)
		}
	}
	return cctx, nil
}

// DialProducer creates and starts a producer: the base
// [DefaultDriver.ProducerOptions] plus opts, the optional startup probe and the
// construction logs. A custom driver composes it:
//
//	func (d CorpDriver) CreateProducer(ctx context.Context, name string, c ConnConfig, rt *governance.Runtime, opts ...producer.Option) (rocketmq.Producer, error) {
//		return d.DefaultDriver.DialProducer(ctx, name, c, append([]producer.Option{producer.WithCredentials(...)}, opts...)...)
//	}
func (d DefaultDriver) DialProducer(ctx context.Context, name string, c ConnConfig, opts ...producer.Option) (rocketmq.Producer, error) {
	cctx, err := d.prepare(ctx, name, c)
	if err != nil {
		return nil, err
	}
	p, err := rocketmq.NewProducer(append(d.ProducerOptions(c), opts...)...)
	if err != nil {
		log.Error(cctx, log.TagAppDef, err, "rocketmq: create producer failed")
		return nil, errutil.Explain(err, "rocketmq: create producer")
	}
	if err := p.Start(); err != nil {
		log.Error(cctx, log.TagAppDef, err, "rocketmq: start producer failed")
		return nil, errutil.Explain(err, "rocketmq: start producer")
	}
	log.Info(cctx, log.TagAppDef, "create rocketmq producer success", log.String("name", name))
	return p, nil
}

// DialPushConsumer creates an unstarted push consumer: the base
// [DefaultDriver.ConsumerOptions] plus opts, the optional startup probe and the
// construction logs. The caller subscribes and starts it and shuts it down. A
// custom driver composes it the same way as DialProducer.
func (d DefaultDriver) DialPushConsumer(ctx context.Context, name string, c ConnConfig, opts ...consumer.Option) (rocketmq.PushConsumer, error) {
	cctx, err := d.prepare(ctx, name, c)
	if err != nil {
		return nil, err
	}
	pc, err := rocketmq.NewPushConsumer(append(d.ConsumerOptions(c), opts...)...)
	if err != nil {
		log.Error(cctx, log.TagAppDef, err, "rocketmq: create push consumer failed")
		return nil, errutil.Explain(err, "rocketmq: create push consumer")
	}
	log.Info(cctx, log.TagAppDef, "create rocketmq push consumer success", log.String("name", name))
	return pc, nil
}

// CreateProducer creates and starts a producer with the base options only.
// Governance is not applied here: it belongs to the direction bean, which owns
// its chain and the producer's shutdown.
func (d DefaultDriver) CreateProducer(ctx context.Context, name string, c ConnConfig, _ *governance.Runtime, opts ...producer.Option) (rocketmq.Producer, error) {
	return d.DialProducer(ctx, name, c, opts...)
}

// CreatePushConsumer creates an unstarted push consumer with the base options
// only. Governance is not applied here: it belongs to the direction bean, which
// owns the consumer's lifecycle.
func (d DefaultDriver) CreatePushConsumer(ctx context.Context, name string, c ConnConfig, _ *governance.Runtime, opts ...consumer.Option) (rocketmq.PushConsumer, error) {
	return d.DialPushConsumer(ctx, name, c, opts...)
}
