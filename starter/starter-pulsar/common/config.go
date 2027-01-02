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

// Package common holds what the pulsar producer and consumer packages share.
// [ConnConfig] is the connection block both direction configs embed by
// property name (url, operation-timeout, connection-timeout, the token and
// TLS keys, ping, health-check-topic, health; there is no ping-timeout because
// the SDK lookup takes no context); [ConnConfig.Validate] enforces the
// cross-field rules at config binding time; the two sides never share a bean.
// [Options] and [Dial] build a pulsar.Client from it; [Probe] and [Ping] are
// the opt-in startup lookup and the runtime health round trip, both against
// HealthCheckTopic. [FromPulsarMsg] builds a [messaging.Message] from a
// received message, and [InjectTraceContext] and [ExtractTraceContext] carry
// the trace context in its properties. [System], [AccessTag] and [ServiceLabel]
// fix the identity every operation declares. The package declares no init and
// registers no bean; the Driver interface and the direction beans live in
// producer and consumer.
package common

import (
	"time"

	"go-spring.org/stdlib/errutil"
)

// ConnConfig is the connection-level half shared, by property name, by the
// outbound (publisher) and inbound (consumer) sides. The two sides never share
// a bean: each declared instance builds its own client over these keys.
//
// Fields are intentionally flat because pulsar-client-go's ClientOptions is
// itself flat; grouping them into nested structs would only add ceremony.
type ConnConfig struct {
	// URL is the Pulsar service URL,
	// e.g., "pulsar://127.0.0.1:6650".
	URL string `value:"${url}" expr:"$ != ''"`

	// OperationTimeout is the timeout for creating producers, subscribing,
	// and looking up topics, e.g., "30s".
	OperationTimeout time.Duration `value:"${operation-timeout:=30s}"`

	// ConnectionTimeout is the timeout for establishing a TCP connection, e.g., "5s".
	ConnectionTimeout time.Duration `value:"${connection-timeout:=5s}"`

	// Token is a JWT authentication token, or a path to a file containing the
	// token when TokenFromFile is true. Leave empty to disable token auth; with
	// TokenFromFile=true, Token must be non-empty (the token file path).
	Token string `value:"${token:=}"`

	// TokenFromFile switches Token to be interpreted as a file path. Validation
	// rejects TokenFromFile=true when Token is empty.
	TokenFromFile bool `value:"${token-from-file:=false}"`

	// TLSTrustCertsFilePath points to a PEM bundle of trusted CA certificates
	// used to verify the broker.
	TLSTrustCertsFilePath string `value:"${tls-trust-certs-file:=}"`

	// TLSCertFile is the client certificate for mTLS. It must be set together
	// with TLSKeyFile; validation rejects a one-sided pair (the SDK would
	// silently ignore it). When both are set, they are wired both as
	// ClientOptions fields and as an Authentication provider via
	// NewAuthenticationTLS.
	TLSCertFile string `value:"${tls-cert-file:=}"`

	// TLSKeyFile is the client private key that pairs with TLSCertFile. It must
	// be set together with TLSCertFile; validation rejects a one-sided pair.
	TLSKeyFile string `value:"${tls-key-file:=}"`

	// TLSAllowInsecure disables server certificate verification. Do not enable
	// in production.
	TLSAllowInsecure bool `value:"${tls-allow-insecure:=false}"`

	// TLSValidateHostname makes the client verify the broker hostname against
	// the certificate. Default is false to preserve pulsar-client-go's default.
	TLSValidateHostname bool `value:"${tls-validate-hostname:=false}"`

	// Ping enables the startup connectivity probe: when true the starter's bean
	// constructor issues a lookup against HealthCheckTopic after the Driver has
	// returned the complete client, failing startup if the broker is
	// unreachable, surfacing bad addresses / auth / TLS early. The Driver
	// itself never probes. Default is false: a broker that is not up yet must
	// not block the application from starting; connectivity problems surface on
	// first use instead. Set true to restore fail-fast behaviour.
	//
	// The SDK call takes no ctx, so the probe's budget is the SDK's own
	// operation timeout; that is why there is no `ping-timeout` key here.
	Ping bool `value:"${ping:=false}"`

	// HealthCheckTopic is the topic used for the startup lookup probe and the
	// runtime health probe. A lookup against a non-existent, non-partitioned
	// topic normally succeeds (returns the topic name), so the default is safe
	// on a fresh cluster.
	HealthCheckTopic string `value:"${health-check-topic:=persistent://public/default/__health_check}"`

	// Health controls whether the starter contributes a health.Indicator bean
	// for this instance (named pulsar-producer:<name> or pulsar-consumer:<name>,
	// depending on the imported starter) for readiness/startup probes. On by
	// default; set false to keep the instance out of the aggregated health
	// report, e.g. when the broker's downtime must not pull the pod out of
	// rotation.
	Health bool `value:"${health:=true}"`
}

// Validate enforces the cross-field rules the tag expressions cannot express
// at config binding time (conf.Bind calls it): the TLS client certificate and
// key must be set together (the SDK silently ignores a one-sided pair), and
// TokenFromFile requires a non-empty Token naming the token file.
func (c ConnConfig) Validate() error {
	if (c.TLSCertFile == "") != (c.TLSKeyFile == "") {
		return errutil.Explain(nil, "pulsar: tls-cert-file and tls-key-file must be set together")
	}
	if c.TokenFromFile && c.Token == "" {
		return errutil.Explain(nil, "pulsar: token-from-file requires token to name the token file")
	}
	return nil
}
