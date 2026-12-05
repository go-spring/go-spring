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

// config.go is the config concept: Per-direction config bound under
// ${spring.messaging.publisher|consumer.<name>}.* (with backend=nats).

package StarterNATS

import (
	"time"

	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
	"go-spring.org/cloud/security"
)

// ConnConfig is the connection-level half shared, by property name, by the
// outbound (publisher) and inbound (consumer) sides. The two sides never share
// a bean: each declared instance dials its own connection over these keys.
type ConnConfig struct {
	// Backend names this instance's implementation; only backend=nats entries
	// are claimed by this starter.
	Backend string `value:"${backend}" expr:"$ == 'nats'"`

	// Driver names the [Driver] bean that builds this connection, selected by
	// bean name. Empty means the by-type Driver bean: a company's bean when one
	// is provided, otherwise the bundled [DefaultDriver].
	Driver string `value:"${driver:=?}"`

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

	// Ping enables the startup connectivity probe: when true the constructor
	// checks the live connection once and fails startup if it is unreachable,
	// surfacing misconfiguration early. Default is false: a backend that is not
	// up yet must not block the application from starting; connectivity problems
	// surface on first use instead. Set true to restore fail-fast behaviour.
	//
	// The check is IsConnected(), no I/O of its own: the budget was spent by
	// nats.Connect (its Timeout option), so there is nothing for a ctx to bound;
	// that is why there is no `ping-timeout` key here.
	Ping bool `value:"${ping:=false}"`
}

// PublisherConfig configures one outbound instance. The embedded Governance
// block is this connection's STATIC timeout/retry baseline for PUBLISHES and
// REQUESTS, seeded into the governance channel at construction. It stays nested
// under `governance` because [resilience.TimeoutRetry] also owns a
// `connect-timeout` key, which the NATS dial option already uses at the top
// level.
//
// Retry stays zero (exactly once) by default ON PURPOSE: a publish is not
// idempotent, so a retry here is a second message.
type PublisherConfig struct {
	ConnConfig

	Governance resilience.TimeoutRetry `value:"${governance}"`
}

// ConsumerConfig configures one inbound instance. Group is the queue group
// (competing consumers) applied to every source; it is required, so every
// configured consumer joins a queue group. A plain broadcast subscription is
// not modelled here.
type ConsumerConfig struct {
	ConnConfig

	// Group is the queue group applied to every source, required.
	Group string `value:"${group}" expr:"$ != ''"`

	// Topics are the subjects to consume, at least one required.
	Topics []string `value:"${topics}" expr:"len($) > 0"`
}
