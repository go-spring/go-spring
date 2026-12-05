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

package StarterKafka

import (
	"time"

	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
	"go-spring.org/cloud/security"
	"go-spring.org/stdlib/errutil"
)

// ConnConfig is the connection-level half shared, by property name, by the
// outbound (publisher) and inbound (consumer) sides. The two sides never share
// a bean: each declared instance builds its own client over these same keys.
type ConnConfig struct {
	// Backend names this instance's implementation; only backend=kafka entries
	// are claimed by this starter.
	Backend string `value:"${backend}" expr:"$ == 'kafka'"`

	// Driver names the [Driver] bean that assembles this instance, selected by
	// bean name. Empty means the by-type Driver bean: a company's bean when one
	// is provided, otherwise the bundled [DefaultDriver].
	Driver string `value:"${driver:=?}"`

	// Brokers is a comma-separated list of seed broker addresses,
	// e.g., "127.0.0.1:9092" or "host1:9092,host2:9092".
	Brokers string `value:"${brokers}" expr:"$ != ''"`

	// SASL configures SASL authentication, disabled by default.
	SASL SASLConfig `value:"${sasl}"`

	// TLS configures transport encryption, disabled by default. It uses the
	// shared spring/cloud/security block so property keys are uniform across
	// starters (cert-file / key-file / ca-file / server-name /
	// insecure-skip-verify).
	TLS security.TLSConfig `value:"${tls}"`

	// Ping enables the startup connectivity probe: when true the constructor
	// pings the broker once and fails startup if it is unreachable, surfacing
	// misconfiguration early. Default is false: a broker that is not up yet must
	// not block the application from starting; connectivity problems surface on
	// first use instead. Set true to restore fail-fast behaviour.
	Ping bool `value:"${ping:=false}"`

	// PingTimeout bounds the startup probe run by Ping. The 1500ms default
	// covers what ONE probe pays - dial, TLS handshake, auth and a trivial
	// request - so raise it only for a genuinely slow handshake; a server that
	// is not up yet is a reason to leave Ping off, not a longer wait.
	PingTimeout time.Duration `value:"${ping-timeout:=1500ms}" expr:"int($) > 0"`
}

// PublisherConfig configures one outbound instance (${spring.messaging.publisher.<name>}).
//
// The embedded [resilience.TimeoutRetry] is this client's STATIC timeout/retry
// baseline for synchronous PRODUCES, seeded into the governance channel at
// construction: the policy a produce runs under when the pushed document names
// no rule for this label. Keys: timeout, connect-timeout, retry.*
//
// Retry stays zero (exactly once) by default ON PURPOSE: a produce is not
// idempotent, so a retry here is a second message.
type PublisherConfig struct {
	ConnConfig

	resilience.TimeoutRetry
}

// ConsumerConfig configures one inbound instance (${spring.messaging.consumer.<name>}).
//
// Group is fixed per consumer: a Kafka client's consumer group is set at client
// construction, so one consumer bean is one group. Topics are the topics this
// consumer reads within that group; all of them are delivered to the single
// application [messaging.Handler], tagged with the topic they came from.
type ConsumerConfig struct {
	ConnConfig

	// Group is the consumer group id (competing consumers within the group).
	Group string `value:"${group}" expr:"$ != ''"`

	// Topics are the topics to consume, at least one required.
	Topics []string `value:"${topics}" expr:"len($) > 0"`
}

// SASLConfig configures SASL authentication. It is shared, by property name,
// across the messaging family so switching implementations does
// not require re-keying the credentials.
type SASLConfig struct {
	// Enabled turns on SASL authentication, default is false.
	Enabled bool `value:"${enabled:=false}"`

	// Mechanism is the SASL mechanism: "plain", "scram-sha-256" or
	// "scram-sha-512", default is "plain".
	Mechanism string `value:"${mechanism:=plain}"`

	// Username is the SASL username.
	Username string `value:"${username:=}"`

	// Password is the SASL password.
	Password string `value:"${password:=}"`
}

// Validate rejects a half-configured SASL block: enabling SASL without both
// credentials would reach the broker and fail there, far from the document that
// caused it. The rule spans two fields, so an expr tag cannot express it.
func (c SASLConfig) Validate() error {
	if c.Enabled && (c.Username == "" || c.Password == "") {
		return errutil.Explain(nil, "kafka: sasl username and password are required when sasl is enabled")
	}
	return nil
}
