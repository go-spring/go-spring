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

// starter.go is the inbound starter's entry point: the component declaration
// and one gs.Server per ${spring.messaging.consumer.<name>} entry whose backend
// is rabbitmq.

// Package StarterRabbitMQConsumer is the inbound half of the rabbitmq
// messaging backend. Blank-importing it declares the rabbitmq-consumer
// component, registers the bundled [DefaultDriver] bean, and binds one
// [Consumer] per ${spring.messaging.consumer.<name>} entry whose backend is
// rabbitmq, as a [gs.Server] named messaging.consumer.<name>; unless
// health=false, each instance also contributes a health.Indicator named
// rabbitmq-consumer:<name>.
//
// [ConsumerConfig] embeds [common.ConnConfig] and adds driver (falling back to
// spring.rabbitmq.consumer.default-driver) and topics, the queues to consume;
// a queue already is the consumer group, so there is no group key. A
// [Consumer] owns its AMQP connection, reachable as [Consumer.Conn], consumes
// every queue on its own channel and delivers each message to the
// application's single [messaging.Handler] through the inbound governance
// handle. When the broker drops the connection, Run redials through the
// [Driver] bean (fixed 1s retry interval), redeclares and resubscribes every
// topic, and resumes consuming. The [Driver] bean named by ${driver} dials the
// connection; the shared connection helpers and identity values live in
// go-spring.org/starter-rabbitmq/common.
package StarterRabbitMQConsumer

import (
	"context"

	"go-spring.org/cloud/actuator/health"
	"go-spring.org/spring/conf"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/starter"
	"go-spring.org/stdlib/flatten"
)

func init() {
	// Component declares the inbound half of the rabbitmq backend. It owns only
	// the consumer prefix; the outbound half is the rabbitmq-producer component.
	starter.Component("rabbitmq-consumer",
		starter.Kind("messaging"),
		starter.Claims("${spring.messaging.consumer}", "rabbitmq"),
		starter.Config[ConsumerConfig](),
	)
	// The package's default Driver bean, registered unconditionally so a driver
	// parameter is never nil. An application or company Driver bean does not
	// displace it: the instance's ${driver} key names the one to use.
	gs.Provide(func() Driver { return DefaultDriver{} }).Name("DefaultDriver")

	// Inbound: one gs.Server per consumer entry. The handler param (index 4) is
	// injected by type: exactly one messaging.Handler bean is expected.
	gs.Module(gs.OnProperty("spring.messaging.consumer"), func(ctx context.Context, r gs.BeanProvider, p flatten.Storage) error {
		claimed, err := conf.BindByBackend[ConsumerConfig](p, "${spring.messaging.consumer}", "rabbitmq")
		if err != nil {
			return err
		}
		for name, c := range claimed {
			r.Provide(NewConsumer,
				gs.IndexArg(0, gs.ContextArg()),
				gs.IndexArg(1, gs.ValueArg(name)),
				gs.IndexArg(2, gs.ValueArg(c)),
				gs.IndexArg(3, gs.TagArg(c.Driver)),
				// Optional application middleware bean, applied around the handler.
				gs.IndexArg(6, gs.TagArg("?")),
			).Name("messaging.consumer." + name).As[gs.Server]()

			// Contribute a readiness/startup indicator for this instance unless
			// the user disabled it (health=false), injecting the bean above by
			// name.
			if c.Health {
				r.Provide(func(cons *Consumer) *health.Indicator {
					return &health.Indicator{Name: "rabbitmq-consumer:" + name, Probe: cons.Ping}
				}, gs.TagArg("messaging.consumer."+name)).Name("rabbitmq-consumer:" + name)
			}
		}
		return nil
	})
}
