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

package StarterKafkaConsumer

import "go-spring.org/starter-kafka/common"

// ConsumerConfig configures one inbound instance (${spring.messaging.consumer.<name>}).
//
// Group is fixed per consumer: a Kafka client's consumer group is set at client
// construction, so one consumer bean is one group. Topics are the topics this
// consumer reads within that group; all of them are delivered to the single
// application messaging.Handler, tagged with the topic they came from.
type ConsumerConfig struct {
	common.ConnConfig

	// Driver names this direction's [Driver] bean that assembles the instance,
	// selected by bean name. An entry that does not set it inherits the
	// implementation's family-level key `spring.kafka.consumer.default-driver` (set
	// once for every entry — the form an organization's baseline uses for "all
	// our consumer instances share a driver"); an empty value means the single Driver
	// bean in the container — fine while the bundled [DefaultDriver] is the only
	// one, an error once a company contributes its own. Naming a bean that does
	// not exist fails construction.
	Driver string `value:"${driver:=${spring.kafka.consumer.default-driver:=}}"`

	// Group is the consumer group id (competing consumers within the group).
	Group string `value:"${group}" expr:"$ != ''"`

	// Topics are the topics to consume, at least one required.
	Topics []string `value:"${topics}" expr:"len($) > 0"`
}
