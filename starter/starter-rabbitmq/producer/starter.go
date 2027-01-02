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

// starter.go is the outbound starter's entry point: the component declaration
// and one messaging.Publisher bean per ${spring.messaging.publisher.<name>}
// entry whose backend is rabbitmq.

// Package StarterRabbitMQProducer is the outbound half of the rabbitmq
// messaging backend. Blank-importing it declares the rabbitmq-producer
// component, registers the bundled [DefaultDriver] bean, and binds one
// [Publisher] per ${spring.messaging.publisher.<name>} entry whose backend is
// rabbitmq, as a [messaging.Publisher] bean named <name>; unless health=false,
// each instance also contributes a health.Indicator named
// rabbitmq-producer:<name>.
//
// [PublisherConfig] embeds [common.ConnConfig] and adds driver (falling back
// to spring.rabbitmq.producer.default-driver) and the top-level
// [resilience.TimeoutRetryBase] keys (timeout, retry.*). A [Publisher] owns its AMQP connection,
// reachable as [Publisher.Conn], declares the queue and opens one channel
// lazily per topic, and publishes to it through the default exchange through
// an [InnerPublisher] chain (identity over governance over the raw
// connection), reorganizable with [Publisher.SetPublishWrapper]. A background
// supervisor reconnects through the [Driver] bean (fixed 1s retry interval)
// when the broker drops the connection and drops the channels cached on the
// dead one. The [Driver] bean named by ${driver} dials the connection; the
// shared connection helpers and identity values live in
// go-spring.org/starter-rabbitmq/common.
package StarterRabbitMQProducer

import (
	"context"

	"go-spring.org/cloud/actuator/health"
	"go-spring.org/cloud/messaging"
	"go-spring.org/spring/conf"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/starter"
	"go-spring.org/stdlib/flatten"
)

func init() {
	// Component declares the outbound half of the rabbitmq backend. It owns only
	// the publisher prefix; the inbound half is the rabbitmq-consumer component.
	starter.Component("rabbitmq-producer",
		starter.Kind("messaging"),
		starter.Claims("${spring.messaging.publisher}", "rabbitmq"),
		starter.Config[PublisherConfig](),
	)
	// The package's default Driver bean, registered unconditionally so a driver
	// parameter is never nil. An application or company Driver bean does not
	// displace it: the instance's ${driver} key names the one to use.
	gs.Provide(func() Driver { return DefaultDriver{} }).Name("DefaultDriver")

	// Outbound: one messaging.Publisher per publisher entry.
	gs.Module(gs.OnProperty("spring.messaging.publisher"), func(ctx context.Context, r gs.BeanProvider, p flatten.Storage) error {
		claimed, err := conf.BindByBackend[PublisherConfig](p, "${spring.messaging.publisher}", "rabbitmq")
		if err != nil {
			return err
		}
		for name, c := range claimed {
			r.Provide(NewPublisher,
				gs.ContextArg(),
				gs.ValueArg(name),
				gs.ValueArg(c),
				gs.TagArg(c.Driver),
			).Name(name).Destroy((*Publisher).Close).
				As[messaging.Publisher]()

			// Contribute a readiness/startup indicator for this instance unless
			// the user disabled it (health=false), injecting the bean above by
			// name.
			if c.Health {
				r.Provide(func(pub *Publisher) *health.Indicator {
					return &health.Indicator{Name: "rabbitmq-producer:" + name, Probe: pub.Ping}
				}, gs.TagArg(name)).Name("rabbitmq-producer:" + name)
			}
		}
		return nil
	})
}
