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

// Package common holds what the mqtt producer and consumer packages share.
// [ConnConfig] is the connection block both direction configs embed by
// property name (backend, broker, client-id, username, password,
// clean-session, keep-alive, connect-timeout, ping, ping-timeout, tls,
// health), so an entry keeps its keys when it switches to backend=mqtt; the
// two sides never share a bean. [Dial] starts one autopaho connection manager
// from it with the direction's callbacks, logging and counting its connection
// events; [Probe] and [Ping] are the opt-in startup wait for the first broker
// connection and the runtime health round trip. [UserCarrier] is the MQTT 5
// user-property view that carries trace context and the load-test marker,
// [HeaderMsgKey] the reserved property the envelope key travels in and
// [DefaultQoS] the level both sides publish and subscribe with. [System],
// [AccessTag] and [ServiceLabel] fix the identity every operation declares.
// The package declares no init and registers no bean; the Driver interface
// and the direction beans live in producer and consumer.
package common

import (
	"time"

	"go-spring.org/cloud/security"
)

// ConnConfig is the connection-level half shared, by property name, by the
// outbound (publisher) and inbound (consumer) sides. The two sides never share
// a bean: each declared instance dials its own connection over these keys.
type ConnConfig struct {
	// Backend names this instance's implementation; only backend=mqtt entries
	// are claimed by this starter.
	Backend string `value:"${backend}" expr:"$ == 'mqtt'"`

	// Broker is the MQTT broker address,
	// e.g., "tcp://127.0.0.1:1883".
	Broker string `value:"${broker}" expr:"$ != ''"`

	// ClientID is the client identifier presented to the broker,
	// default is empty (the client library generates one).
	ClientID string `value:"${client-id:=}"`

	// Username is the auth username, default is empty.
	Username string `value:"${username:=}"`

	// Password is the auth password, default is empty.
	Password string `value:"${password:=}"`

	// CleanSession controls whether the broker discards session state
	// on disconnect, default is true.
	CleanSession bool `value:"${clean-session:=true}"`

	// KeepAlive is the interval between PING packets, default is "30s".
	KeepAlive time.Duration `value:"${keep-alive:=30s}"`

	// ConnectTimeout bounds how long Connect waits for the broker,
	// 0 disables the timeout, default is "10s".
	ConnectTimeout time.Duration `value:"${connect-timeout:=10s}"`

	// Ping enables the startup connectivity probe: when true the starter's bean
	// construction path waits once for the first broker connection, after the
	// Driver has returned the manager, and fails startup if it cannot connect,
	// surfacing misconfiguration early. The driver itself only constructs; it
	// does not probe. Default is false: a broker that is not up yet must not
	// block the application from starting; connectivity problems surface on
	// first publish/consume instead. Set true to restore fail-fast behaviour.
	Ping bool `value:"${ping:=false}"`

	// PingTimeout bounds the startup probe run by Ping. The 1500ms default
	// covers what ONE probe pays - connect, TLS handshake, auth - so raise it
	// only for a genuinely slow handshake; a broker that is not up yet is a
	// reason to leave Ping off, not a longer wait.
	PingTimeout time.Duration `value:"${ping-timeout:=1500ms}" expr:"int($) > 0"`

	// TLS configures transport security for MQTTS. Use a "ssl://" or "tls://"
	// broker URL together with TLS.Enabled.
	TLS security.TLSConfig `value:"${tls}"`

	// Health controls whether the starter contributes a health.Indicator bean
	// for this instance (named mqtt-producer:<name> or mqtt-consumer:<name>,
	// depending on the imported starter) for readiness/startup probes. On by
	// default; set false to keep the instance out of the aggregated health
	// report, e.g. when the broker's downtime must not pull the pod out of
	// rotation.
	Health bool `value:"${health:=true}"`
}
