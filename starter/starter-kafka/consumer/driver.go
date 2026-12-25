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
// the bundled DefaultDriver, which owns consumer client assembly. The shared
// option/dial helpers live in common; a company replaces only this side's
// driver when it needs its own consumer assembly.

package StarterKafkaConsumer

import (
	"context"

	"github.com/twmb/franz-go/pkg/kgo"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/starter-kafka/common"
)

// Driver defines how to create a Kafka consumer client (a *kgo.Client). It is a
// CONTAINER BEAN: the starter registers the bundled [DefaultDriver]
// unconditionally, so the injected parameter is never nil, and a company or
// umbrella starter may provide its own Driver bean (its constructor returns
// StarterKafkaConsumer.) — the instance's ${driver} key decides which one is
// used. A custom driver is a bean, so it may inject the configuration/beans it
// needs — e.g. company config bound from a properties file at wiring time.
//
// The method returns the client COMPLETE: group and topics fixed at
// construction (a franz-go reality), constructed and logged. A Driver does NOT
// probe — the optional startup probe (config Ping/PingTimeout) belongs to the
// starter's bean construction path and runs only after the driver has returned
// the complete client. name is the instance name, used by the construction logs;
// it is OPAQUE to the driver — never branch on it: per-instance differences belong in ConsumerConfig, and picking another implementation belongs to the entry's ${driver} key.
//
// [DefaultDriver] is the base: a company driver embeds it, calls
// [common.BaseOptions], appends its own options and calls [common.Dial].
//
// runtime supplies the container's service-governance capabilities (see
// [inbound.Runtime]). The bundled default ignores it — governance is applied
// one step up, by the direction bean that owns the returned client — but it
// stays in the interface so company drivers that need it keep a stable seam.
type Driver interface {
	CreateConsumerClient(ctx context.Context, name string, config ConsumerConfig, runtime *inbound.Runtime) (*kgo.Client, error)
}

// DefaultDriver is the base driver. It owns consumer-specific assembly and is
// meant to be composed, not rewritten. It never probes.
type DefaultDriver struct{}

// CreateConsumerClient creates the consumer client. Group and topics are fixed
// here, at construction — a franz-go client's consumer group and topics cannot
// change afterwards. Offsets are committed only when a record is explicitly
// MARKED: a record the governance layer refused is never committed, so it is
// redelivered instead of silently lost.
func (d DefaultDriver) CreateConsumerClient(ctx context.Context, name string, config ConsumerConfig, runtime *inbound.Runtime) (*kgo.Client, error) {
	opts, err := common.BaseOptions(ctx, config.ConnConfig)
	if err != nil {
		return nil, err
	}
	opts = append(opts,
		kgo.ConsumerGroup(config.Group),
		kgo.ConsumeTopics(config.Topics...),
		kgo.AutoCommitMarks(),
	)
	_ = runtime // governance is applied by the direction bean, one step up
	return common.Dial(ctx, name, config.Brokers, opts)
}
