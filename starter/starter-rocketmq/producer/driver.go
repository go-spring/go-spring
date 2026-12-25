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

// driver.go is this direction's construction seam: the Driver interface and
// the bundled DefaultDriver. The shared credential-pair check lives in common;
// a company replaces only this side's driver when it needs its own producer
// assembly.
//
// The SDK keeps its own logger: rlog's Logger interface carries no caller and
// SetLogger replaces its default logger wholesale, so there is nothing to adapt
// faithfully. Its lines go to the SDK's sink (stderr by default, level from
// ROCKETMQ_GO_LOG_LEVEL) outside go-spring's log pipeline.

package StarterRocketMQProducer

import (
	"context"
	"time"

	"github.com/apache/rocketmq-client-go/v2"
	"github.com/apache/rocketmq-client-go/v2/primitive"
	"github.com/apache/rocketmq-client-go/v2/producer"
	"go-spring.org/cloud/governance/dataplane/outbound"
	"go-spring.org/log"
	"go-spring.org/starter-rocketmq/common"
	"go-spring.org/stdlib/errutil"
)

// Internal producer defaults. The SDK's send timeout and internal retry count
// are implementation details of "publish", not messaging capabilities, so they
// are not configurable.
const (
	producerSendTimeout = 3 * time.Second
	producerSendRetries = 2
)

// Driver defines how to create a RocketMQ producer. It is a CONTAINER BEAN: the
// starter registers the bundled [DefaultDriver] unconditionally, so the injected
// parameter is never nil, and a company or umbrella starter may provide its own
// Driver bean (its constructor returns StarterRocketMQProducer.) — the
// instance's ${driver} key decides which one is used. A custom driver is a bean,
// so it may inject the configuration/beans it needs.
//
// CreateProducer returns a STARTED producer that the direction bean keeps
// private and owns. opts carry the direction identity the caller knows (the
// producer group) and are appended after the driver's own options; they are
// never handed to applications. A driver only constructs: it does not probe.
// The optional startup probe (config Ping) runs in the starter's bean
// construction path, after the driver returns. name is the instance name, used
// by the construction logs; it is OPAQUE to the driver — never branch on it: per-instance differences belong in ConnConfig, and picking another implementation belongs to the entry's ${driver} key.
//
// runtime supplies the container's facilities (see [outbound.Runtime]); it is
// one object rather than a parameter per capability so this interface stays
// stable as capabilities are added.
type Driver interface {
	CreateProducer(ctx context.Context, name string, config common.ConnConfig,
		runtime *outbound.Runtime, opts ...producer.Option) (rocketmq.Producer, error)
}

// DefaultDriver is the base driver. It owns the producer option assembly and is
// meant to be composed, not rewritten: a company driver embeds it and calls
// [DefaultDriver.DialProducer] with its own extra options.
type DefaultDriver struct{}

// ProducerOptions assembles the common producer options from the connection
// config. A custom driver appends its own options after these and calls
// [DefaultDriver.DialProducer]; the caller's per-producer options are appended
// last, so they win on conflict.
func (d DefaultDriver) ProducerOptions(c common.ConnConfig) []producer.Option {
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

// DialProducer creates and starts a producer: the base
// [DefaultDriver.ProducerOptions] plus opts, and the construction logs. It does
// not probe; the direction bean runs the startup probe after this returns. A
// custom driver composes it:
//
//	func (d CorpDriver) CreateProducer(ctx context.Context, name string, config common.ConnConfig, rt *outbound.Runtime, opts ...producer.Option) (rocketmq.Producer, error) {
//		return d.DefaultDriver.DialProducer(ctx, name, config, append([]producer.Option{producer.WithCredentials(...)}, opts...)...)
//	}
func (d DefaultDriver) DialProducer(ctx context.Context, name string, c common.ConnConfig, opts ...producer.Option) (rocketmq.Producer, error) {
	if err := common.Prepare(ctx, name, c); err != nil {
		return nil, err
	}
	p, err := rocketmq.NewProducer(append(d.ProducerOptions(c), opts...)...)
	if err != nil {
		log.Error(ctx, log.TagAppDef, err, "rocketmq: create producer failed")
		return nil, errutil.Explain(err, "rocketmq: create producer")
	}
	if err := p.Start(); err != nil {
		log.Error(ctx, log.TagAppDef, err, "rocketmq: start producer failed")
		return nil, errutil.Explain(err, "rocketmq: start producer")
	}
	log.Info(ctx, log.TagAppDef, "create rocketmq producer success", log.String("name", name))
	return p, nil
}

// CreateProducer creates and starts a producer with the base options only.
// Governance is not applied here: it belongs to the direction bean, which owns
// its chain and the producer's shutdown.
func (d DefaultDriver) CreateProducer(ctx context.Context, name string, config common.ConnConfig, _ *outbound.Runtime, opts ...producer.Option) (rocketmq.Producer, error) {
	return d.DialProducer(ctx, name, config, opts...)
}
