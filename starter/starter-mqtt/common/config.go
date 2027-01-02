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
// property name (broker, client-id, username, password,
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
	"net/url"
	"strings"
	"time"

	"go-spring.org/cloud/security"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/netutil"
)

// ConnConfig is the connection-level half shared, by property name, by the
// outbound (publisher) and inbound (consumer) sides. The two sides never share
// a bean: each declared instance dials its own connection over these keys.
type ConnConfig struct {
	// Broker is the MQTT broker address, e.g., "tcp://127.0.0.1:1883". The URL
	// scheme selects the transport: tcp, mqtt, ws (or none) is plaintext;
	// ssl, tls, mqtts, mqtt+ssl, tcps and wss use TLS.
	Broker string `value:"${broker}" expr:"$ != ''"`

	// ClientID is the client identifier presented to the broker, default is
	// empty. An empty id asks an MQTT 5 broker to assign one and return it as
	// AssignedClientID in CONNACK.
	ClientID string `value:"${client-id:=}"`

	// Username is the auth username, default is empty.
	Username string `value:"${username:=}"`

	// Password is the auth password, default is empty.
	Password string `value:"${password:=}"`

	// CleanSession sets the MQTT 5 Clean Start flag on the first connection
	// only (autopaho's CleanStartOnInitialConnection): true clears existing
	// session state when the first connection is made; later reconnects by the
	// same manager use Clean Start false. Default is true.
	CleanSession bool `value:"${clean-session:=true}"`

	// KeepAlive is the interval between PING packets, default is "30s". It
	// travels as a 16-bit count of seconds, so a negative value or one over
	// 65535s is rejected at bind time instead of wrapping to another interval.
	KeepAlive time.Duration `value:"${keep-alive:=30s}" expr:"int($) >= 0 && int($) <= 65535000000000"`

	// ConnectTimeout bounds one broker connect attempt, default is "10s".
	// 0 falls back to autopaho's 10s default; it does not disable the timeout.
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

	// TLS supplies an optional custom TLS configuration. Whether the connection
	// uses TLS is chosen by the broker URL scheme (ssl/tls/mqtts/mqtt+ssl/tcps/wss
	// use TLS; tcp/mqtt/ws or no scheme is plaintext); TLS.Enabled only decides
	// whether this block (ca-file/cert-file/key-file/server-name/
	// insecure-skip-verify) is built and loaded. With a TLS scheme and
	// TLS.Enabled=false the client uses Go's default TLS configuration and the
	// keys in this block are ignored; with a plaintext scheme TLS.Enabled=true
	// adds no TLS and is rejected by Validate at binding.
	TLS security.TLSConfig `value:"${tls}"`

	// Health controls whether the starter contributes a health.Indicator bean
	// for this instance (named mqtt-producer:<name> or mqtt-consumer:<name>,
	// depending on the imported starter) for readiness/startup probes. On by
	// default; set false to keep the instance out of the aggregated health
	// report, e.g. when the broker's downtime must not pull the pod out of
	// rotation.
	Health bool `value:"${health:=true}"`
}

// Validate rejects an undialable broker scheme and the two contradictory
// scheme/TLS combinations that would otherwise connect with a transport other
// than the configured one. The broker URL scheme alone picks the transport
// (plaintext: tcp, mqtt, ws or none; TLS: ssl, tls, mqtts, mqtt+ssl, tcps,
// wss), and tls.enabled only decides whether the custom TLS block is built and
// loaded: tls.enabled with a plaintext scheme adds no TLS, and custom TLS keys
// with tls.enabled=false are ignored. It runs at binding through conf's
// Validator hook (the binder calls it on both direction configs, which embed
// ConnConfig). An empty broker is left to the field's expr check.
func (c ConnConfig) Validate() error {
	if c.Broker == "" {
		return nil
	}
	displayBroker := netutil.RedactURL(c.Broker)
	u, err := url.Parse(c.Broker)
	if err != nil {
		err = netutil.RedactURLInError(err, c.Broker)
		return errutil.Explain(err, "mqtt: parse broker url %q", displayBroker)
	}
	switch strings.ToLower(u.Scheme) {
	case "", "mqtt", "tcp", "ws":
		if c.TLS.Enabled {
			return errutil.Explain(nil, "mqtt: broker %q has a plaintext scheme, so tls.enabled=true adds no TLS; use a TLS scheme (ssl, tls, mqtts, mqtt+ssl, tcps, wss) or disable tls", displayBroker)
		}
	case "ssl", "tls", "mqtts", "mqtt+ssl", "tcps", "wss":
		if !c.TLS.Enabled && (c.TLS.CAFile != "" || c.TLS.CertFile != "" || c.TLS.KeyFile != "" ||
			c.TLS.ServerName != "" || c.TLS.InsecureSkipVerify) {
			return errutil.Explain(nil, "mqtt: broker %q uses TLS, but tls.enabled=false ignores the custom tls keys; set tls.enabled=true to load them or remove them", displayBroker)
		}
	default:
		return errutil.Explain(nil, "mqtt: unsupported broker scheme %q in %q; use tcp, mqtt, ws or no scheme for plaintext, or ssl, tls, mqtts, mqtt+ssl, tcps, wss for TLS", u.Scheme, displayBroker)
	}
	return nil
}
