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

// Package common holds what the nats producer and consumer packages share.
// [ConnConfig] is the connection block both direction configs embed by
// property name (backend, url, the auth and reconnect keys, tls, ping,
// ping-timeout, health), so an entry keeps its keys when it switches to
// backend=nats; the two sides never share a bean. [Options] and [Dial] dial
// one *nats.Conn from it, logging and counting its connection-state events;
// [CheckStartupConnectivity] and [Ping] are the opt-in startup check and the
// runtime health round trip. [ToNatsMsg] and [FromNatsMsg] map a
// [messaging.Message] to and from a nats.Msg, and [InjectW3C] and [ExtractW3C]
// carry the trace context in its headers. [System], [AccessTag] and
// [ServiceLabel] fix the identity every operation declares. The package
// declares no init and registers no bean; the Driver interface and the
// direction beans live in producer and consumer.
package common

import (
	"time"

	"go-spring.org/cloud/security"
)

// ConnConfig is the connection-level half shared, by property name, by the
// outbound (publisher) and inbound (consumer) sides. The two sides never share
// a bean: each declared instance dials its own connection over these keys.
type ConnConfig struct {
	// Backend names this instance's implementation; only backend=nats entries
	// are claimed by this starter.
	Backend string `value:"${backend}" expr:"$ == 'nats'"`

	// URL is the NATS server URL, e.g., "nats://127.0.0.1:4222".
	// Multiple servers may be comma-separated.
	URL string `value:"${url}" expr:"$ != ''"`

	// Name is the connection name reported to the server, default is empty.
	Name string `value:"${name:=}"`

	// Username is the auth username, default is empty.
	Username string `value:"${username:=}"`

	// Password is the auth password, default is empty.
	Password string `value:"${password:=}"`

	// Token is the auth token, an alternative to username/password,
	// default is empty.
	Token string `value:"${token:=}"`

	// CredsFile is the path to a NATS credentials file (JWT + nkey seed),
	// used for decentralized (NATS 2.x / NGS) auth. Default is empty.
	CredsFile string `value:"${creds-file:=}"`

	// NKeyFile is the path to an nkey seed file used for nkey auth,
	// an alternative to CredsFile. Default is empty.
	NKeyFile string `value:"${nkey-file:=}"`

	// TLS configures the transport security for the connection.
	TLS security.TLSConfig `value:"${tls}"`

	// MaxReconnects is the maximum number of reconnect attempts,
	// -1 means unlimited, default is 60.
	MaxReconnects int `value:"${max-reconnects:=60}"`

	// ReconnectWait is the delay between reconnect attempts, default is "2s".
	ReconnectWait time.Duration `value:"${reconnect-wait:=2s}"`

	// ConnectTimeout bounds how long the initial dial waits, default is "5s".
	ConnectTimeout time.Duration `value:"${connect-timeout:=5s}"`

	// Ping enables the startup connectivity probe: when true the starter's bean
	// construction path performs one bounded round trip on the live connection,
	// after the Driver has returned it, and fails startup if the server does not
	// answer, surfacing misconfiguration early. The driver itself only
	// constructs; it does not probe. Default is false: a backend that is not up
	// yet must not block the application from starting; connectivity problems
	// surface on first use instead. Set true to restore fail-fast behaviour.
	Ping bool `value:"${ping:=false}"`

	// PingTimeout bounds the startup probe run by Ping. The 1500ms default
	// covers one flush round trip; a server that is not up yet is a reason to
	// leave Ping off, not a longer wait.
	PingTimeout time.Duration `value:"${ping-timeout:=1500ms}" expr:"int($) > 0"`

	// Health controls whether the starter contributes a health.Indicator bean
	// for this instance (named nats-producer:<name> or nats-consumer:<name>,
	// depending on the imported starter) for readiness/startup probes. On by
	// default; set false to keep the instance out of the aggregated health
	// report, e.g. when the broker's downtime must not pull the pod out of
	// rotation.
	Health bool `value:"${health:=true}"`
}
