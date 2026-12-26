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

// record.go holds what both directions share about a message: the identity
// values (system name, access tag, service label) every operation declares and
// the reserved header the envelope's ordering key travels in. The direction
// beans and their AMQP conversions live in producer and consumer.

package common

import (
	"go-spring.org/cloud/governance/capability/label"
	"go-spring.org/log"
	"go-spring.org/stdlib/netutil"
)

// System is the messaging.system value every operation declares.
const System = "rabbitmq"

// AccessTag is the log tag the access lines of both directions carry.
var AccessTag = log.RegisterAppTag("rabbitmq", "access")

// ServiceLabel fixes the governance label limiter/breaker state is scoped by:
// the virtual host (falling back to the redacted URL when none is configured).
func ServiceLabel(vhost, rawURL string) string {
	return label.ServiceLabel("rabbitmq", vhost, netutil.RedactURL(rawURL))
}

// HeaderMsgKey carries the envelope's ordering key across AMQP: AMQP has no
// per-message key concept, so the driver round-trips msg.Key through this
// reserved header and restores it on consume. The AMQP MessageId is NOT used
// for it — it carries the envelope's unique message id instead (see
// publishingFor).
const HeaderMsgKey = "x-msg-key"
