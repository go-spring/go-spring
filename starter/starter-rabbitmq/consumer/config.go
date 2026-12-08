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

	// Topics are the queues to consume, at least one required.
	Topics []string `value:"${topics}" expr:"len($) > 0"`
}
