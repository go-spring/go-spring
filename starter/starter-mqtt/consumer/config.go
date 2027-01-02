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

package StarterMQTTConsumer

import "go-spring.org/starter-mqtt/common"

// ConsumerConfig configures one inbound instance. Group maps onto an MQTT 5
// shared subscription ("$share/<group>/<topic>"), so replicas of the same
// service share the load; empty is a plain subscription (every consumer gets
// every message).
type ConsumerConfig struct {
	common.ConnConfig

	// Driver names this direction's [Driver] bean that assembles the instance,
	// selected by bean name. An entry that does not set it inherits the
	// implementation's family-level key `spring.mqtt.consumer.default-driver` (set
	// once for every entry — the form an organization's baseline uses for "all
	// our mqtt instances share a driver"); an empty value means the single Driver
	// bean in the container — fine while the bundled [DefaultDriver] is the only
	// one, an error once a company contributes its own. Naming a bean that does
	// not exist fails construction.
	Driver string `value:"${driver:=${spring.mqtt.consumer.default-driver:=}}"`

	// Group is the shared-subscription group. Empty is a plain subscription.
	// It must not contain '/' (the shared-subscription separator).
	Group string `value:"${group:=}" expr:"$ not contains '/'"`

	// Topics are the topics to consume, at least one required.
	Topics []string `value:"${topics}" expr:"len($) > 0"`
}
