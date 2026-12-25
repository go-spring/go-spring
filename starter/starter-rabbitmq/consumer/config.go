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

package StarterRabbitMQConsumer

import "go-spring.org/starter-rabbitmq/common"

// ConsumerConfig configures one inbound instance. Topics are the queues to
// consume; a RabbitMQ queue already IS the consumer group, so no group key is
// modelled (competing consumers arise from several instances sharing a queue).
type ConsumerConfig struct {
	common.ConnConfig

	// Driver names this direction's [Driver] bean that assembles the instance,
	// selected by bean name. An entry that does not set it inherits the
	// implementation's family-level key `spring.rabbitmq.consumer.default-driver` (set
	// once for every entry — the form an organization's baseline uses for "all
	// our rabbitmq instances share a driver"); an empty value means the single Driver
	// bean in the container — fine while the bundled [DefaultDriver] is the only
	// one, an error once a company contributes its own. Naming a bean that does
	// not exist fails construction.
	Driver string `value:"${driver:=${spring.rabbitmq.consumer.default-driver:=}}"`

	// Topics are the queues to consume, at least one required.
	Topics []string `value:"${topics}" expr:"len($) > 0"`
}
