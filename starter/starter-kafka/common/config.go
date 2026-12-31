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

// Package common holds what the kafka producer and consumer packages share.
// [ConnConfig] is the connection block both direction configs embed by
// property name (backend, brokers, sasl, tls, ping, ping-timeout, health), so
// an entry keeps its keys when it switches to backend=kafka; the two sides
// never share a bean. [BaseOptions], [Dial] and [Probe] assemble a franz-go
// client from it and run the opt-in startup ping. [ToRecord], [FromRecord] and
// [RecordCarrier] map a [messaging.Message] to and from a kgo.Record and carry
// trace context and the load-test marker on its headers. [System], [AccessTag]
// and [ServiceLabel] fix the identity every operation declares. The package
// declares no init and registers no bean; the Driver interface and the
// direction beans live in producer and consumer.
package common

import (
	"strings"
	"time"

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

	// Ping enables the startup connectivity probe: when true the starter's bean
	// constructor pings the broker once, after the Driver has returned the
	// complete client, and fails startup if it is unreachable, surfacing
	// misconfiguration early. The Driver itself never probes. Default is false:
	// a broker that is not up yet must not block the application from starting;
	// connectivity problems surface on first use instead. Set true to restore
	// fail-fast behaviour.
	Ping bool `value:"${ping:=false}"`

	// PingTimeout bounds the startup probe run by Ping. The 1500ms default
	// covers what ONE probe pays - dial, TLS handshake, auth and a trivial
	// request - so raise it only for a genuinely slow handshake; a server that
	// is not up yet is a reason to leave Ping off, not a longer wait.
	PingTimeout time.Duration `value:"${ping-timeout:=1500ms}" expr:"int($) > 0"`

	// Health controls whether the starter contributes a health.Indicator bean
	// for this instance (named kafka-producer:<name> or kafka-consumer:<name>,
	// depending on the imported starter) for readiness/startup probes. On by
	// default; set false to keep the instance out of the aggregated health
	// report, e.g. when the broker's downtime must not pull the pod out of
	// rotation.
	Health bool `value:"${health:=true}"`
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
	if !c.Enabled {
		return nil
	}
	if c.Username == "" || c.Password == "" {
		return errutil.Explain(nil, "kafka: sasl username and password are required when sasl is enabled")
	}
	switch strings.ToLower(c.Mechanism) {
	case "", "plain", "scram-sha-256", "scram-sha-512":
	default:
		return errutil.Explain(nil, "unsupported kafka sasl mechanism: %q", c.Mechanism)
	}
	return nil
}
