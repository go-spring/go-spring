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

	// Group is the consumer group id (competing consumers within the group).
	Group string `value:"${group}" expr:"$ != ''"`

	// Topics are the topics to consume, at least one required.
	Topics []string `value:"${topics}" expr:"len($) > 0"`
}
