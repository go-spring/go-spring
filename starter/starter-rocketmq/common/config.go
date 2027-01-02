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

// Package common holds what the rocketmq producer and consumer packages share.
// [ConnConfig] is the connection block both direction configs embed by
// property name (name-servers, instance-name, access-key, secret-key, ping,
// ping-timeout, health); [ConnConfig.Validate] enforces the credential pair
// rule at config binding time; the two sides never share a bean. The library
// has no client-wide object, so nothing is dialed here: [Prepare] only logs the
// construction, and each direction turns the keys into producer or consumer
// options itself.
// [Probe] and [Ping] are the opt-in startup probe and the runtime health round
// trip, both a bounded TCP dial over the name-server list. [System],
// [AccessTag] and [ServiceLabel] fix the identity every operation declares.
// The package declares no init and registers no bean; the Driver interface and
// the direction beans live in producer and consumer.
package common

import (
	"time"

	"go-spring.org/stdlib/errutil"
)

// ConnConfig is the connection-level half shared, by property name, by the
// outbound (publisher) and inbound (consumer) sides. The two sides never share
// a bean: each declared instance owns its own producer or consumer over these
// keys.
//
// Fields are intentionally flat, mirroring rocketmq-client-go's option model:
// the underlying library has no client-wide options struct — name servers,
// credentials and instance name are repeated on every producer/consumer — so
// the direction drivers turn these keys into producer and consumer options at
// construction.
type ConnConfig struct {
	// NameServers is the RocketMQ NameServer address list,
	// e.g., "127.0.0.1:9876". At least one address is required.
	NameServers []string `value:"${name-servers}" expr:"len($) > 0"`

	// InstanceName distinguishes multiple client instances running in the same
	// process or on the same host. Leave empty for the SDK default ("DEFAULT").
	// Set it (e.g., to the PID) when several producers/consumers must not share
	// one underlying remoting client.
	InstanceName string `value:"${instance-name:=}"`

	// AccessKey is the ACL access key. Both AccessKey and SecretKey must be set
	// together to enable credentials; leave both empty to disable ACL. The pair
	// is checked by Validate at config binding time.
	AccessKey string `value:"${access-key:=}"`

	// SecretKey is the ACL secret key that pairs with AccessKey. The pair is
	// checked by Validate at config binding time.
	SecretKey string `value:"${secret-key:=}"`

	// Ping enables the startup connectivity probe: when true a TCP dial is
	// issued against the first reachable NameServer address after the driver
	// returns the client and the direction bean is assembled, so a wrong
	// address list fails startup instead of surfacing on the first
	// produce/consume. Default is false: a name server
	// that is not up yet must not block the application from starting;
	// connectivity problems surface on first use instead. Set true to restore
	// fail-fast behaviour. RocketMQ's remoting layer connects lazily and would
	// otherwise swallow the error until the first produce/consume.
	Ping bool `value:"${ping:=false}"`

	// PingTimeout bounds the startup probe run by the direction bean when Ping
	// is set. The probe only performs a TCP dial against the NameServer
	// addresses: the SDK has no TLS, so there is no TLS handshake,
	// authentication or request in the budget. The 1500ms default covers that
	// dial; raise it only for a genuinely slow network. A server that is not up
	// yet is a reason to leave Ping off, not a longer wait.
	PingTimeout time.Duration `value:"${ping-timeout:=1500ms}" expr:"int($) > 0"`

	// Health controls whether the starter contributes a health.Indicator bean
	// for this instance (named rocketmq-producer:<name> or
	// rocketmq-consumer:<name>, depending on the imported starter) for
	// readiness/startup probes. On by default; set false to keep the instance out
	// of the aggregated health report, e.g. when the broker's downtime must not
	// pull the pod out of rotation.
	Health bool `value:"${health:=true}"`
}

// Validate is the conf.Validator hook, called by config binding: access-key and
// secret-key must be set together, since either half alone enables no
// credential and fails far from the configuration that caused it.
func (c ConnConfig) Validate() error {
	if (c.AccessKey == "") != (c.SecretKey == "") {
		return errutil.Explain(nil, "rocketmq: access-key and secret-key must be set together")
	}
	return nil
}
