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
// the bundled DefaultDriver. The shared dial helpers live in common; a company
// replaces only this side's driver when it needs its own producer assembly.

package StarterRabbitMQProducer

import (
	"context"

	amqp "github.com/rabbitmq/amqp091-go"
	"go-spring.org/cloud/governance/dataplane/outbound"
	"go-spring.org/cloud/messaging/connstate"
	"go-spring.org/starter-rabbitmq/common"
)

// componentName is this direction's OTel instrumentation scope.
const componentName = "go-spring.org/starter-rabbitmq/producer"

// Driver defines how to create the connection a publisher runs over (an
// *amqp.Connection). It is a CONTAINER BEAN: the starter registers the bundled
// [DefaultDriver] unconditionally, so the injected parameter is never nil, and a
// company or umbrella starter may provide its own Driver bean — the instance's
// ${driver} key decides which one is used. A custom driver is a bean, so it may
// inject the configuration/beans it needs.
//
// CreateConn returns the connection COMPLETE: dialed, logged. name is the
// instance name, used by the construction logs; it is OPAQUE to the driver — never branch on it: per-instance differences belong in PublisherConfig, and picking another implementation belongs to the entry's ${driver} key.
// A Driver must not probe: the
// opt-in startup probe (config Ping) runs in the publisher constructor, after
// CreateConn returns. [DefaultDriver] is the base: a company driver embeds it
// and calls [common.Dial].
// CreateConn is called again to replace a connection the broker dropped: the
// starter redials through this Driver with the same name, config and runtime,
// so an implementation must return a fresh *amqp.Connection per call and keep
// no one-shot state across calls.
//
// runtime supplies the container's facilities (see [outbound.Runtime]); it is
// one object rather than a parameter per capability so this interface stays
// stable as capabilities are added. The bundled default ignores it.
type Driver interface {
	CreateConn(ctx context.Context, name string, config PublisherConfig, runtime *outbound.Runtime) (*amqp.Connection, error)
}

// DefaultDriver is the base driver. It owns the direction's instrumentation
// scope and is meant to be composed, not rewritten. It never probes.
type DefaultDriver struct {
	// Observe is the observability adapter the connection-state counter
	// reports through; nil uses the direction's default OTel observer. A
	// company driver that embeds DefaultDriver may set it.
	Observe connstate.Observer
}

// CreateConn dials the connection with the base configuration. Governance is not
// applied here: it belongs to the direction bean, which owns its publish chain.
func (d DefaultDriver) CreateConn(ctx context.Context, name string, config PublisherConfig, _ *outbound.Runtime) (*amqp.Connection, error) {
	observe := d.Observe
	if observe == nil {
		obs, err := connstate.NewOTelObserver(componentName, common.System)
		if err != nil {
			return nil, err
		}
		observe = obs
	}
	return common.Dial(ctx, name, config.ConnConfig, observe)
}
