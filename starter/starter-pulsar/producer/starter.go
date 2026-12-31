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
// entry whose backend is pulsar.

// Package StarterPulsarProducer is the outbound half of the pulsar messaging
// backend. Blank-importing it declares the pulsar-producer component,
// registers the bundled [DefaultDriver] bean, and binds one [Publisher] per
// ${spring.messaging.publisher.<name>} entry whose backend is pulsar, as a
// [messaging.Publisher] bean named <name>; unless health=false, each instance
// also contributes a health.Indicator named pulsar-producer:<name>.
//
// [PublisherConfig] embeds [common.ConnConfig] and adds driver (falling back
// to spring.pulsar.producer.default-driver) and the top-level
// [resilience.TimeoutRetry] keys. A [Publisher] owns its pulsar.Client and the
// outbound executor; Pulsar binds a producer to one topic, so it creates one
// lazily per topic and caches it, and Close releases them all. The [Driver]
// bean named by ${driver} creates the client; the shared connection, message
// and identity helpers live in go-spring.org/starter-pulsar/common.
package StarterPulsarProducer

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
	// Component declares the outbound half of the pulsar backend. It owns only
	// the publisher prefix; the inbound half is the pulsar-consumer component.
	starter.Component("pulsar-producer",
		starter.Kind("messaging"),
		starter.Claims("${spring.messaging.publisher}", "pulsar"),
		starter.Config[PublisherConfig](),
	)
	// The package's default Driver bean, registered unconditionally so a driver
	// parameter is never nil. An application or company Driver bean does not
	// displace it: the instance's ${driver} key names the one to use.
	gs.Provide(func() Driver { return DefaultDriver{} }).Name("DefaultDriver")

	// Outbound: one messaging.Publisher per publisher entry.
	gs.Module(gs.OnProperty("spring.messaging.publisher"), func(ctx context.Context, r gs.BeanProvider, p flatten.Storage) error {
		claimed, err := conf.BindByBackend[PublisherConfig](p, "${spring.messaging.publisher}", "pulsar")
		if err != nil {
			return err
		}
		for name, c := range claimed {
			r.Provide(NewPublisher,
				gs.IndexArg(0, gs.ContextArg()),
				gs.IndexArg(1, gs.ValueArg(name)),
				gs.IndexArg(2, gs.ValueArg(c)),
				gs.IndexArg(3, gs.TagArg(c.Driver)),
			).Name(name).Destroy((*Publisher).Close).
				As[messaging.Publisher]()

			// Contribute a readiness/startup indicator for this instance unless
			// the user disabled it (health=false), injecting the bean above by
			// name.
			if c.Health {
				indicatorName := "pulsar-producer:" + name
				r.Provide(func(pub *Publisher) *health.Indicator {
					return &health.Indicator{Name: indicatorName, Probe: pub.Ping}
				}, gs.TagArg(name)).Name(indicatorName)
			}
		}
		return nil
	})
}
