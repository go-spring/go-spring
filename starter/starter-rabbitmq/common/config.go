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
// property name (url, vhost, heartbeat, tls, ping, health; there is no
// ping-timeout because the SDK channel open takes no context); the two sides
// never share a bean. [Dial] opens the *amqp.Connection, with TLS when the URL
// is amqps://, bounds its TCP dial by the caller's ctx, and bridges its close
// and blocked events into the log and the connection-state counter; the
// direction beans call it again to redial after a connection drop. [Probe] and
// [Ping] are the opt-in startup channel open and the runtime health round
// trip. [HeaderMsgKey] is the reserved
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
	// URL is the AMQP connection URL,
	// e.g., "amqp://guest:guest@127.0.0.1:5672/".
	// The URL scheme selects the transport: "amqps://" negotiates TLS,
	// "amqp://" is plaintext.
	URL string `value:"${url}" expr:"$ != ''"`

	// Vhost overrides the virtual host parsed from the URL, default is empty.
	Vhost string `value:"${vhost:=}"`

	// Heartbeat is the interval for connection heartbeats. Default is 10s;
	// 0 falls back to the SDK's 10s DialConfig default (not the server's
	// interval). A negative value is rejected at bind time.
	Heartbeat time.Duration `value:"${heartbeat:=10s}" expr:"int($) >= 0"`

	// TLS supplies an optional custom TLS configuration. Whether the connection
	// uses TLS is chosen by the URL scheme ("amqps://" negotiates TLS,
	// "amqp://" is always plaintext); TLS.Enabled only decides whether this
	// block (ca-file/cert-file/key-file/server-name/insecure-skip-verify) is
	// built and loaded. With "amqps://" and TLS.Enabled=false the SDK uses the
	// TLS settings from the URI query or the system roots and the keys in this
	// block are ignored; with "amqp://" TLS.Enabled=true does not add TLS.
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
