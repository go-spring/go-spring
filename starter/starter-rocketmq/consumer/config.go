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

package StarterRocketMQConsumer

import "go-spring.org/starter-rocketmq/common"

// ConsumerConfig configures one inbound instance. Group is the RocketMQ
// consumer group (clustering mode, i.e. competing consumers within the group);
// it is required. Topics are the topics consumed within the group.
type ConsumerConfig struct {
	common.ConnConfig

	// Group is the consumer group id, required.
	Group string `value:"${group}" expr:"$ != ''"`

	// Topics are the topics to consume, at least one required.
	Topics []string `value:"${topics}" expr:"len($) > 0"`
}
