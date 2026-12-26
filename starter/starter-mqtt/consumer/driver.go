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
// the bundled DefaultDriver. The shared dial helper lives in common; a company
// replaces only this side's driver when it needs its own consumer assembly.

package StarterMQTTConsumer

import (
	"context"

	"github.com/eclipse/paho.golang/autopaho"
	"github.com/eclipse/paho.golang/paho"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/cloud/messaging/connstate"
	"go-spring.org/starter-mqtt/common"
)

// componentName is this direction's OTel instrumentation scope.
const componentName = "go-spring.org/starter-mqtt/consumer"

// Driver defines how to create the connection a consumer subscribes over. It is
// a CONTAINER BEAN: the starter registers the bundled [DefaultDriver]
// unconditionally, so the injected parameter is never nil, and a company or
// umbrella starter may provide its own Driver bean (its constructor returns
// StarterMQTTConsumer.) — the instance's ${driver} key decides which one is
// used. A custom driver is a bean, so it may inject the configuration/beans it
// needs.
//
// CreateConsumer returns the inbound half's connection type, which carries the
// inbound callbacks: autopaho fixes them at construction, so the consumer
// installs its delivery route and reconnect restore into it after construction.
// A driver only constructs: it does not probe. The fail-fast first-connection
// wait is run by the starter's bean constructor after the driver returns the
// connection. name is the instance name, used by the
// construction logs; it is OPAQUE to the driver — never branch on it, as
// per-instance differences belong in ConnConfig and picking another
// implementation belongs to the entry's ${driver} key.
//
// runtime supplies the container's facilities (see [inbound.Runtime]); it is
// one object rather than a parameter per capability so this interface stays
// stable as capabilities are added.
//
// A custom driver composes [DefaultDriver] and calls [common.Dial], inheriting
// the connection assembly and construction logging.
type Driver interface {
	CreateConsumer(ctx context.Context, name string, config common.ConnConfig, runtime *inbound.Runtime) (*ConsumerConn, error)
}

// DefaultDriver is the base driver. It owns the direction's instrumentation
// scope and is meant to be composed, not rewritten.
type DefaultDriver struct {
	// Observe is the observability adapter the connection-state counter
	// reports through; nil uses the direction's default OTel observer. A
	// company driver that embeds DefaultDriver may set it.
	Observe connstate.Observer
}

// CreateConsumer dials the inbound half and installs its callbacks: deliveries
// route into the consumer, and every reconnect asks it to restore its
// subscriptions.
func (d DefaultDriver) CreateConsumer(ctx context.Context, name string, config common.ConnConfig, _ *inbound.Runtime) (*ConsumerConn, error) {
	observe := d.Observe
	if observe == nil {
		obs, err := connstate.NewOTelObserver(componentName, common.System)
		if err != nil {
			return nil, err
		}
		observe = obs
	}
	cc := &ConsumerConn{}
	cm, err := common.Dial(ctx, name, config, observe,
		[]func(paho.PublishReceived) (bool, error){cc.onDelivery},
		func(*autopaho.ConnectionManager) {
			// The restore must outlive the constructor context: reconnects
			// happen long after startup. The manager itself never changes, so
			// only the subscriptions need restoring.
			cc.reconnected(context.WithoutCancel(ctx))
		})
	if err != nil {
		return nil, err
	}
	cc.setConn(cm)
	return cc, nil
}
