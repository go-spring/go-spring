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
// the bundled DefaultDriver. The shared option/dial helpers live in common; a
// company replaces only this side's driver when it needs its own consumer
// assembly.

package StarterPulsarConsumer

import (
	"context"

	"github.com/apache/pulsar-client-go/pulsar"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/starter-pulsar/common"
)

// Driver defines how to create the Pulsar client a consumer subscribes over. It
// is a CONTAINER BEAN: the starter registers the bundled [DefaultDriver]
// unconditionally, so the injected parameter is never nil, and a company or
// umbrella starter may provide its own Driver bean (its constructor returns
// StarterPulsarConsumer.) — the instance's ${driver} key decides which one is
// used. A custom driver is a bean, so it may inject the configuration/beans it
// needs.
//
// CreateConsumerClient returns the client COMPLETE: constructed and logged. A
// Driver does NOT probe — the optional startup probe (config Ping) belongs to
// the starter's bean construction path and runs only after the driver has
// returned the complete client. Governance is not attached here: it belongs to
// the direction bean, which owns its inbound handle. name is the instance name,
// used by the construction logs; it is OPAQUE to the driver — never branch on
// it, as per-instance differences belong in ConsumerConfig and picking another
// implementation belongs to the entry's ${driver} key.
//
// runtime supplies the container's facilities (see [inbound.Runtime]); it is
// one object rather than a parameter per capability so this interface stays
// stable as capabilities are added.
//
// A custom driver composes [DefaultDriver] and calls [common.Dial], inheriting
// the option assembly and construction logging.
type Driver interface {
	CreateConsumerClient(ctx context.Context, name string, config ConsumerConfig, runtime *inbound.Runtime) (pulsar.Client, error)
}

// DefaultDriver is the base driver. It owns the generic client assembly —
// ClientOptions, authentication (mTLS / token), TLS, pulsar.NewClient and the
// construction logs — and is meant to be composed, not rewritten. It never
// probes.
//
// The SDK keeps its own logger: pulsar's log.Logger interface has no caller and
// is swapped wholesale, so there is nothing to adapt faithfully. Its lines go to
// the SDK's sink outside go-spring's log pipeline.
type DefaultDriver struct{}

// CreateConsumerClient dials the base configuration. Governance is not attached
// here: it belongs to the direction bean, which owns its inbound handle.
func (d DefaultDriver) CreateConsumerClient(ctx context.Context, name string, config ConsumerConfig, _ *inbound.Runtime) (pulsar.Client, error) {
	return common.Dial(ctx, name, config.ConnConfig)
}
