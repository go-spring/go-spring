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
// a company replaces only this side's driver when it needs its own consumer
// assembly.
//
// The SDK keeps its own logger: rlog's Logger interface carries no caller and
// SetLogger replaces its default logger wholesale, so there is nothing to adapt
// faithfully. Its lines go to the SDK's sink (stderr by default, level from
// ROCKETMQ_GO_LOG_LEVEL) outside go-spring's log pipeline.

package StarterRocketMQConsumer

import (
	"context"

	"github.com/apache/rocketmq-client-go/v2"
	"github.com/apache/rocketmq-client-go/v2/consumer"
	"github.com/apache/rocketmq-client-go/v2/primitive"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/log"
	"go-spring.org/starter-rocketmq/common"
	"go-spring.org/stdlib/errutil"
)

// Driver defines how to create a RocketMQ push consumer. It is a CONTAINER BEAN:
// the starter registers the bundled [DefaultDriver] unconditionally, so the
// injected parameter is never nil, and a company or umbrella starter may provide
// its own Driver bean (its constructor returns StarterRocketMQConsumer.) — the
// instance's ${driver} key decides which one is used. A custom driver is a bean,
// so it may inject the configuration/beans it needs.
//
// CreatePushConsumer returns an UNSTARTED push consumer that the direction bean
// keeps private and owns: the SDK's documented usage is Subscribe then Start.
// opts carry the direction identity the caller knows (the consumer group) and
// are appended after the driver's own options; they are never handed to
// applications. A driver only constructs: it does not probe. The optional
// startup probe (config Ping) runs in the starter's bean construction path,
// after the driver returns. name is the instance name, used by the construction
// logs; it is OPAQUE to the driver — never branch on it: per-instance differences belong in ConnConfig, and picking another implementation belongs to the entry's ${driver} key.
//
// runtime supplies the container's facilities (see [inbound.Runtime]); it is
// one object rather than a parameter per capability so this interface stays
// stable as capabilities are added.
type Driver interface {
	CreatePushConsumer(ctx context.Context, name string, config common.ConnConfig,
		runtime *inbound.Runtime, opts ...consumer.Option) (rocketmq.PushConsumer, error)
}

// DefaultDriver is the base driver. It owns the consumer option assembly and is
// meant to be composed, not rewritten: a company driver embeds it and calls
// [DefaultDriver.DialPushConsumer] with its own extra options.
type DefaultDriver struct{}

// ConsumerOptions assembles the common push consumer options from the
// connection config. A custom driver appends its own options after these and
// calls [DefaultDriver.DialPushConsumer]; the caller's per-consumer options
// (the group) are appended last, so they win on conflict.
func (d DefaultDriver) ConsumerOptions(c common.ConnConfig) []consumer.Option {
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

// DialPushConsumer creates an unstarted push consumer: the base
// [DefaultDriver.ConsumerOptions] plus opts, and the construction logs. It does
// not probe; the direction bean runs the startup probe after this returns. The
// caller subscribes and starts it and shuts it down. A custom driver composes
// it the same way as DialProducer.
func (d DefaultDriver) DialPushConsumer(ctx context.Context, name string, c common.ConnConfig, opts ...consumer.Option) (rocketmq.PushConsumer, error) {
	if err := common.Prepare(ctx, name, c); err != nil {
		return nil, err
	}
	pc, err := rocketmq.NewPushConsumer(append(d.ConsumerOptions(c), opts...)...)
	if err != nil {
		log.Error(ctx, log.TagAppDef, err, "rocketmq: create push consumer failed")
		return nil, errutil.Explain(err, "rocketmq: create push consumer")
	}
	log.Info(ctx, log.TagAppDef, "create rocketmq push consumer success", log.String("name", name))
	return pc, nil
}

// CreatePushConsumer creates an unstarted push consumer with the base options
// only. Governance is not applied here: it belongs to the direction bean, which
// owns the consumer's lifecycle.
func (d DefaultDriver) CreatePushConsumer(ctx context.Context, name string, config common.ConnConfig, _ *inbound.Runtime, opts ...consumer.Option) (rocketmq.PushConsumer, error) {
	return d.DialPushConsumer(ctx, name, config, opts...)
}
