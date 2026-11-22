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

// config.go is the config concept: the per-instance Config bound under
// ${spring.memcached}.* and the Driver selection key.

package StarterMemcached

import (
	"go-spring.org/cloud/discovery"
	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
)

// Config defines Memcached client connection configuration.
type Config struct {
	// Servers is the list of Memcached server addresses to connect to,
	// e.g., "127.0.0.1:11211". Requests are sharded across the servers.
	// Either Servers or ServiceName must be set.
	Servers []string `value:"${servers:=}"`

	// ServiceName is the service discovery name for the Memcached cluster. When
	// set (and mesh mode is not enabled), Servers is ignored and the server list
	// is resolved once at startup through the registered discovery backend.
	//
	// Note: gomemcache shards keys across a static server set chosen at client
	// creation, so — unlike the dialer-based redis starters — the address list
	// is resolved a single time at boot (fail-fast) rather than kept live. A
	// changing cluster membership requires a restart to pick up. In mesh mode
	// discovery is skipped entirely and Servers is used as-is.
	// Addressing is the shared discovery-citation block (see discovery.Addressing
	// for the shared contract); the family-specific caveats above the fields it
	// replaced still apply. Discovery falls back to ${spring.memcached.default.discovery} via
	// the starter wiring.
	discovery.Addressing

	// Scheme narrows discovery to endpoints of one transport scheme (e.g. "tls",
	// "https"). Empty (the default) returns every scheme; set it when a service
	// exposes both plain and secure instances and this client should reach only
	// one. Only consulted when ServiceName is set.
	Scheme string `value:"${scheme:=}"`

	// MaxIdleConns is the maximum number of idle connections kept per server,
	// 0 uses the driver default (2).
	MaxIdleConns int `value:"${max-idle-conns:=0}"`

	// Ping enables the startup connectivity probe: when true the constructor
	// pings the backend once and fails startup if it is unreachable, surfacing
	// misconfiguration early. Default is false: a backend that is not up yet
	// must not block the application from starting; connectivity problems
	// surface on first use instead. Set true to restore fail-fast behaviour.
	Ping bool `value:"${ping:=false}"`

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
	// leg ever stays open. Keys: timeout, connect-timeout, retry.* — the
	// same shape [discovery.Addressing] uses for its shared block.
	resilience.TimeoutRetry
}
