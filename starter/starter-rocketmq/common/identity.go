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

// identity.go holds the identity values both directions declare: the
// messaging.system, the access-log tag and the governance service label. The
// direction beans live in producer and consumer.

package common

import (
	"strings"

	"go-spring.org/cloud/governance/capability/label"
	"go-spring.org/log"
)

// System is the messaging.system value every operation declares.
const System = "rocketmq"

// AccessTag is the log tag the access lines of both directions carry.
var AccessTag = log.RegisterAppTag("rocketmq", "access")

// ServiceLabel fixes the governance label a name-server list scopes
// limiter/breaker state by: "rocketmq:" followed by the comma-joined list.
func ServiceLabel(nameServers []string) string {
	return label.ServiceLabel(System, strings.Join(nameServers, ","))
}
