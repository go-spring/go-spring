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

// config.go holds the connection block both direction starters embed, by
// property name: the outbound (publisher) and inbound (consumer) sides never
// share a bean, but they dial over these same keys.

// Package common holds what the rabbitmq producer and consumer packages share.
// [ConnConfig] is the connection block both direction configs embed by
// property name (backend, url, vhost, heartbeat, tls, ping, health; there is
// no ping-timeout because the SDK channel open takes no context), so an entry
// keeps its keys when it switches to backend=rabbitmq; the two sides never
// share a bean. [Dial] opens the *amqp.Connection, with TLS when the URL is
// amqps://, and bridges its close and blocked events into the log and the
// connection-state counter; [Probe] and [Ping] are the opt-in startup channel
// open and the runtime health round trip. [HeaderMsgKey] is the reserved
// header the envelope key travels in. [System], [AccessTag] and [ServiceLabel]
// fix the identity every operation declares. The package declares no init and
// registers no bean; the Driver interface and the direction beans, with their
// AMQP conversions, live in producer and consumer.
package common

import (
	"time"

	"go-spring.org/cloud/security"
)

// ConnConfig is the connection-level half shared, by property name, by the
// outbound (publisher) and inbound (consumer) sides. The two sides never share
// a bean: each declared instance dials its own connection over these keys.
type ConnConfig struct {
	// Backend names this instance's implementation; only backend=rabbitmq entries
	// are claimed by this starter.
	Backend string `value:"${backend}" expr:"$ == 'rabbitmq'"`

	// URL is the AMQP connection URL,
	// e.g., "amqp://guest:guest@127.0.0.1:5672/".
	// Use the "amqps://" scheme (or set TLS.Enabled) to negotiate TLS.
	URL string `value:"${url}" expr:"$ != ''"`

	// Vhost overrides the virtual host parsed from the URL, default is empty.
	Vhost string `value:"${vhost:=}"`

	// Heartbeat is the interval for connection heartbeats,
	// 0 uses the URL/server default, e.g., "10s".
	Heartbeat time.Duration `value:"${heartbeat:=10s}"`

	// TLS configures transport encryption. It is activated either explicitly by
	// TLS.Enabled=true or implicitly when the URL uses the "amqps://" scheme;
	// the certificate files are optional and only needed for a custom CA or
	// mTLS.
	TLS security.TLSConfig `value:"${tls}"`

	// Ping enables the startup connectivity probe: when true the constructor
	// opens and closes a probe channel once and fails startup if the AMQP layer
	// is unreachable, surfacing misconfiguration early. Default is false.
	//
	// The SDK call takes no ctx (conn.Channel blocks on the connection's own
	// dial/handshake settings), so that is the budget; there is no
	// `ping-timeout` key here for that reason.
	Ping bool `value:"${ping:=false}"`

	// Health controls whether the starter contributes a health.Indicator bean
	// for this instance (named rabbitmq-producer:<name> or
	// rabbitmq-consumer:<name>, depending on the imported starter) for
	// readiness/startup probes. On by default; set false to keep the instance out
	// of the aggregated health report, e.g. when the broker's downtime must not
	// pull the pod out of rotation.
	Health bool `value:"${health:=true}"`
}
