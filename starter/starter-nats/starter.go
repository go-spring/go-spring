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

// starter.go is the DI glue: two gs registrations, one per direction. Each
// ${spring.messaging.publisher|consumer} entry whose backend is nats becomes its
// own bean over its own connection — the directions never share a bean.

package StarterNATS

import (
	"go-spring.org/cloud/messaging"
	"go-spring.org/cloud/messaging/connstate"
	"go-spring.org/log"
	"go-spring.org/spring/conf"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/starter"
	"go-spring.org/stdlib/flatten"
)

// The starter's identity: the log tag its access lines carry, the instrumentation
// component scope every meter and tracer reports under, and the messaging.system
// value its operations carry.
var accessTag = log.RegisterAppTag("nats", "access")

const componentName = "go-spring.org/starter-nats"

const natsSystem = "nats"

func init() {
	// Component declares what this starter contributes.
	starter.Component("nats",
		starter.Kind("messaging"),
		starter.Claims("${spring.messaging.publisher}", "nats"),
		starter.Claims("${spring.messaging.consumer}", "nats"),
		starter.Config[PublisherConfig](),
		starter.Config[ConsumerConfig](),
	)
	// The package's default observer bean: an application that contributes its
	// own Observer bean takes precedence. The driver builds it next to the
	// handlers it counts for, because nats.Conn's Set*Handler methods REPLACE a
	// slot rather than chaining: a counter installed from the starter's
	// lifecycle would silently displace whatever handlers a custom Driver had set.
	gs.Provide(func() (connstate.Observer, error) {
		return connstate.NewOTelObserver(componentName, natsSystem)
	}).Condition(gs.OnMissingBean[connstate.Observer]()).Caller(1)

	// The package's default Driver bean: an application or company Driver bean
	// takes precedence, so a driver parameter is never nil.
	gs.Provide(func(obs connstate.Observer) Driver {
		return DefaultDriver{Observe: obs}
	}).Condition(gs.OnMissingBean[Driver]()).Caller(1)

	// Outbound: one messaging.Publisher per publisher entry.
	gs.Module(gs.OnProperty("spring.messaging.publisher"), func(r gs.BeanProvider, p flatten.Storage) error {
		claimed, err := conf.BindByBackend[PublisherConfig](p, "${spring.messaging.publisher}", "nats")
		if err != nil {
			return err
		}
		for name, c := range claimed {
			r.Provide(newPublisher,
				gs.IndexArg(1, gs.ValueArg(name)),
				gs.IndexArg(2, gs.ValueArg(c)),
				gs.IndexArg(3, gs.TagArg(c.Driver)),
			).Name(name).Destroy((*Publisher).Close).
				Export(gs.As[messaging.Publisher]()).Caller(1)
		}
		return nil
	})

	// Inbound: one gs.Server per consumer entry. The handler param (index 4) is
	// injected by type: exactly one messaging.Handler bean is expected.
	gs.Module(gs.OnProperty("spring.messaging.consumer"), func(r gs.BeanProvider, p flatten.Storage) error {
		claimed, err := conf.BindByBackend[ConsumerConfig](p, "${spring.messaging.consumer}", "nats")
		if err != nil {
			return err
		}
		for name, c := range claimed {
			r.Provide(newConsumer,
				gs.IndexArg(1, gs.ValueArg(name)),
				gs.IndexArg(2, gs.ValueArg(c)),
				gs.IndexArg(3, gs.TagArg(c.Driver)),
				// Optional application middleware bean, applied around the handler.
				gs.IndexArg(6, gs.TagArg("?")),
			).Name(name).Export(gs.As[gs.Server]()).Caller(1)
		}
		return nil
	})
}
