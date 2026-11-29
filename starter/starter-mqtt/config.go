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

package StarterMQTT

import (
	"time"

	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
	"go-spring.org/cloud/security"
)

// ConnConfig is the connection-level half shared, by property name, by the
// outbound (publisher) and inbound (consumer) sides. The two sides never share
// a bean: each declared instance dials its own connection over these keys.
type ConnConfig struct {
	// Backend names this instance's implementation; only backend=mqtt entries
	// are claimed by this starter.
	Backend string `value:"${backend}" expr:"$ == 'mqtt'"`

	// Driver names the [Driver] bean that assembles this instance, selected by
	// bean name. "?" (the default) means the by-type Driver bean: a company's
	// bean when one is provided, otherwise the bundled [DefaultDriver]. Naming
	// a bean that does not exist fails construction.
	Driver string `value:"${driver:=?}"`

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

	// TLS configures transport security for MQTTS. Use a "ssl://" or "tls://"
	// broker URL together with TLS.Enabled.
	TLS security.TLSConfig `value:"${tls}"`
}

// PublisherConfig configures one outbound instance. The embedded Governance
// block is this instance's STATIC timeout/retry baseline, seeded into the
// governance channel at construction. It stays nested under `governance`
// because [resilience.TimeoutRetry] also owns a `connect-timeout` key, which
// the MQTT dial option already uses at the top level.
type PublisherConfig struct {
	ConnConfig

	Governance resilience.TimeoutRetry `value:"${governance}"`
}

// ConsumerConfig configures one inbound instance. Group maps onto an MQTT 5
// shared subscription ("$share/<group>/<topic>"), so replicas of the same
// service share the load; empty is a plain subscription (every consumer gets
// every message).
type ConsumerConfig struct {
	ConnConfig

	// Group is the shared-subscription group. Empty is a plain subscription.
	// It must not contain '/' (the shared-subscription separator).
	Group string `value:"${group:=}"`

	// Topics are the topics to consume, at least one required.
	Topics []string `value:"${topics}" expr:"len($) > 0"`
}
