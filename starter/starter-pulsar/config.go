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

package StarterPulsar

import (
	"time"

	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
)

// ConnConfig is the connection-level half shared, by property name, by the
// outbound (publisher) and inbound (consumer) sides. The two sides never share
// a bean: each declared instance builds its own client over these keys.
//
// Fields are intentionally flat because pulsar-client-go's ClientOptions is
// itself flat; grouping them into nested structs would only add ceremony.
type ConnConfig struct {
	// Backend names this instance's implementation; only backend=pulsar entries
	// are claimed by this starter.
	Backend string `value:"${backend}" expr:"$ == 'pulsar'"`

	// Driver names the [Driver] bean that assembles this instance, selected by
	// bean name. Empty means the by-type Driver bean: a company's bean when one
	// is provided, otherwise the bundled [DefaultDriver].
	Driver string `value:"${driver:=?}"`

	// URL is the Pulsar service URL,
	// e.g., "pulsar://127.0.0.1:6650".
	URL string `value:"${url}" expr:"$ != ''"`

	// OperationTimeout is the timeout for creating producers, subscribing,
	// and looking up topics, e.g., "30s".
	OperationTimeout time.Duration `value:"${operation-timeout:=30s}"`

	// ConnectionTimeout is the timeout for establishing a TCP connection, e.g., "5s".
	ConnectionTimeout time.Duration `value:"${connection-timeout:=5s}"`

	// Token is a JWT authentication token, or a path to a file containing the
	// token when TokenFromFile is true. Leave empty to disable token auth.
	Token string `value:"${token:=}"`

	// TokenFromFile switches Token to be interpreted as a file path.
	TokenFromFile bool `value:"${token-from-file:=false}"`

	// TLSTrustCertsFilePath points to a PEM bundle of trusted CA certificates
	// used to verify the broker.
	TLSTrustCertsFilePath string `value:"${tls-trust-certs-file:=}"`

	// TLSCertFile is the client certificate for mTLS. When both TLSCertFile and
	// TLSKeyFile are set, they are wired both as ClientOptions fields and as an
	// Authentication provider via NewAuthenticationTLS.
	TLSCertFile string `value:"${tls-cert-file:=}"`

	// TLSKeyFile is the client private key that pairs with TLSCertFile.
	TLSKeyFile string `value:"${tls-key-file:=}"`

	// TLSAllowInsecure disables server certificate verification. Do not enable
	// in production.
	TLSAllowInsecure bool `value:"${tls-allow-insecure:=false}"`

	// TLSValidateHostname makes the client verify the broker hostname against
	// the certificate. Default is false to preserve pulsar-client-go's default.
	TLSValidateHostname bool `value:"${tls-validate-hostname:=false}"`

	// Ping enables the startup connectivity probe: when true a lookup is issued
	// against HealthCheckTopic right after the client is built, failing startup
	// if the broker is unreachable, surfacing bad addresses / auth / TLS early.
	// Default is false: a broker that is not up yet must not block the
	// application from starting; connectivity problems surface on first use
	// instead. Set true to restore fail-fast behaviour.
	//
	// The SDK call takes no ctx, so the probe's budget is the SDK's own
	// operation timeout; that is why there is no `ping-timeout` key here.
	Ping bool `value:"${ping:=false}"`

	// HealthCheckTopic is the topic used for the startup lookup probe. A
	// lookup against a non-existent, non-partitioned topic normally succeeds
	// (returns the topic name), so the default is safe on a fresh cluster.
	HealthCheckTopic string `value:"${health-check-topic:=persistent://public/default/__health_check}"`
}

// PublisherConfig configures one outbound instance. The embedded
// [resilience.TimeoutRetry] is this client's STATIC timeout/retry baseline for
// synchronous PRODUCES, seeded into the governance channel at construction.
//
// Retry stays zero (exactly once) by default ON PURPOSE: a send is not
// idempotent, so a retry here is a second message.
type PublisherConfig struct {
	ConnConfig

	resilience.TimeoutRetry
}

// ConsumerConfig configures one inbound instance. Group is the Pulsar
// subscription name (a shared subscription, i.e. competing consumers); it is
// required. Sources are the topics consumed under that subscription.
type ConsumerConfig struct {
	ConnConfig

	// Group is the subscription name, required.
	Group string `value:"${group}" expr:"$ != ''"`

	// Topics are the topics to consume, at least one required.
	Topics []string `value:"${topics}" expr:"len($) > 0"`
}
