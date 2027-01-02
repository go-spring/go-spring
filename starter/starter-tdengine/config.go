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

package StarterTDengine

import (
	"time"

	"go-spring.org/cloud/governance/dataplane/outbound/connpool"
	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
	"go-spring.org/cloud/security"
	"go-spring.org/stdlib/errutil"
)

// defaultPingTimeout matches the PingTimeout key's default, used when a
// hand-built Client carries a zero timeout.
const defaultPingTimeout = 1500 * time.Millisecond

// Config defines the TDengine client configuration.
//
// The starter speaks the websocket wire protocol through the official
// driver-go/v3 taosWS driver — pure Go, no client library install, no CGO.
type Config struct {
	// Driver names the [Driver] bean that assembles this instance's client,
	// selected by bean name. An entry that does not set it inherits the family-level
	// `spring.tdengine.default-driver` (set once for every entry — the form an
	// organization's baseline uses for "all our instances share a driver"); an
	// empty value means the single Driver bean in the container — fine while
	// the bundled [DefaultDriver] is the only one, an error once the
	// application contributes its own. Naming a bean that does not exist fails
	// construction.
	Driver string `value:"${driver:=${spring.tdengine.default-driver:=}}"`

	// DSN is the TDengine websocket DSN in the driver's unified format:
	// [user[:password]@]ws(host:port)/[dbname][?params],
	// e.g., "root:taosdata@ws(127.0.0.1:6041)/power".
	DSN string `value:"${dsn}" expr:"$ != ''"`

	// TLS is the shared security.TLSConfig block. The taosWS driver negotiates
	// TLS by endpoint scheme and exposes only one verification knob
	// (SkipVerify), with no hook for certificates or the peer name:
	//
	//   - tls.enabled forces every endpoint to wss (it turns encryption on
	//     without rewriting the DSN);
	//   - tls.insecure-skip-verify maps to the driver's skipVerify;
	//   - tls.ca-file, tls.cert-file, tls.key-file and tls.server-name cannot
	//     be honoured (driver-go's ws/unified.Config has only Net and
	//     SkipVerify), so Validate rejects them instead of accepting keys that
	//     would silently never take effect.
	//
	// With tls.enabled false the DSN scheme still decides: "wss(...)" (or the
	// DSN parameter skipVerify=true) keeps working as before.
	TLS security.TLSConfig `value:"${tls}"`

	// Pool is the shared connection-pool block (see [connpool.Settings]), the
	// one every pooled starter binds the same way. This driver runs a native
	// database/sql pool, so the block is translated onto it: MaxActive is
	// SetMaxOpenConns, MaxIdle is SetMaxIdleConns, MaxLifetime is
	// SetConnMaxLifetime (a connection's total age — the same meaning
	// database/sql gives it). Pool metrics are always registered when the
	// runtime carries a pool observer.
	Pool connpool.Settings `value:"${pool}"`

	// Ping enables the startup connectivity probe: when true the constructor
	// pings the backend once and fails startup if it is unreachable, surfacing
	// misconfiguration early. Default is false: a backend that is not up yet
	// must not block the application from starting; connectivity problems
	// surface on first use instead. Set true to restore fail-fast behaviour.
	Ping bool `value:"${ping:=false}"`

	// PingTimeout bounds the starter's own health probe (the startup ping and
	// the health indicator), enforced on the starter's wall clock: the probe
	// returns within this budget even though the taosWS driver ignores request
	// contexts. The driver call behind a timed-out probe keeps running until
	// its own socket timeout. A server that is not up yet is a reason to leave
	// Ping off.
	PingTimeout time.Duration `value:"${ping-timeout:=1500ms}" expr:"int($) > 0"`

	// Health controls whether the starter contributes a health.Indicator bean
	// for this instance (readiness/startup probes via starter-actuator). On by
	// default; set false to keep this instance out of the aggregated health
	// report, e.g. for a backend whose downtime must not pull the pod out of
	// rotation.
	Health bool `value:"${health:=true}"`

	// The embedded [resilience.TimeoutRetry] is this instance's STATIC
	// timeout/retry baseline, seeded into the governance channel at
	// construction: the policy a call runs under when the pushed document
	// names no rule for this label — a pushed rule always wins, so this is
	// the "set a sensible default in config, adjust urgently through
	// governance" split. A leg left unset adopts the family's conservative
	// floor for it, field-wise (see [resilience.Conservative]) — no budget
	// leg ever stays open. Keys: timeout, connect-timeout, retry.*.
	resilience.TimeoutRetry
}

// Validate rejects the tls keys the taosWS driver cannot express. The driver
// (github.com/taosdata/driver-go/v3 ws/unified) builds its websocket dialer
// from Net (ws/wss) and a single SkipVerify boolean — there is no TLSConfig or
// dialer hook — so a custom CA, a client certificate pair and a server-name
// override would be dead keys. Failing at bind time keeps the config honest.
func (c Config) Validate() error {
	if c.TLS.CAFile != "" || c.TLS.CertFile != "" || c.TLS.KeyFile != "" || c.TLS.ServerName != "" {
		return errutil.Explain(nil, "tdengine: tls.ca-file, tls.cert-file, tls.key-file and tls.server-name are not supported: the taosWS driver exposes only wss and skipVerify (no certificate hook)")
	}
	return nil
}
