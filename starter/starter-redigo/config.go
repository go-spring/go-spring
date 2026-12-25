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

package StarterRedigo

import (
	"go-spring.org/cloud/discovery"
	"go-spring.org/cloud/governance/dataplane/outbound/connpool"
	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
	"go-spring.org/cloud/security"
)

// Config defines Redis connection configuration.
type Config struct {
	// Backend names this instance's implementation; only backend=redigo
	// entries are claimed by this starter (conf.BindByBackend). The family
	// prefix is the CAPABILITY (spring.redis) because callers inject the neutral
	// [go-spring.org/cloud/redis.Client], not redigo's own type.
	Backend string `value:"${backend}" expr:"$ == 'redigo'"`

	// Driver names the [Driver] bean that assembles this instance's pool, selected
	// by bean name. An entry that does not set it inherits the implementation's
	// family-level key `spring.redigo.default-driver` (set once for every
	// entry — the form an organization's baseline uses for "all our redigo
	// instances share a driver"); an empty value means the single Driver bean in
	// the container — fine while the bundled [DefaultDriver] is the only one, an
	// error once the application contributes its own. Naming a bean that does
	// not exist fails construction.
	Driver string `value:"${driver:=${spring.redigo.default-driver:=}}"`

	// Addr is the Redis server address, e.g., "127.0.0.1:6379".
	// Either Addr or ServiceName must be set.
	Addr string `value:"${addr:=}"`

	// Password is the Redis server password, default is empty.
	Password string `value:"${password:=}"`

	// DB is the Redis database number, default is 0.
	DB int `value:"${db:=0}"`

	// Username is the Redis ACL username, default is empty.
	Username string `value:"${username:=}"`

	// Pool is the shared connection-pool block (see [connpool.Settings]):
	// the ceiling, idle depth, lifetimes and the metrics switch every pooled
	// starter binds the same way. This driver runs the family's own pool, so
	// every knob takes effect: MaxActive is the per-endpoint ceiling, MaxIdle
	// the idle depth, MaxLifetime the connection's total age (retired on
	// release and on reuse, never mid-use). Pool metrics are always registered
	// when the runtime carries a pool observer. Connection establishment
	// carries no static bound of its own: it runs on the governed round's
	// context.
	Pool connpool.Settings `value:"${pool}"`

	// MaxBatchSize is the most commands one pipeline write carries on a
	// connection. A wider batch is sent in consecutive chunks on the same
	// connection — still one call to the caller — so a large batch never
	// holds one unbounded write/read cycle. A failure in one chunk stops the
	// batch there: the failing chunk's commands carry the failure, the
	// commands of every chunk after it answer the family's ErrNotSent. Zero
	// (the default) sends a whole batch in one write.
	MaxBatchSize int `value:"${max-batch-size:=0}" expr:"$ >= 0"`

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

	// Addressing is the shared discovery-citation block: ServiceName switches
	// the entry to discovery routing (Addr is then ignored), Discovery cites
	// the backend bean by name. There is no family-wide fallback — an entry
	// that routes by service-name must name its backend itself. See
	// discovery.Addressing for the shared contract.
	discovery.Addressing

	// Scheme narrows discovery to endpoints of one transport scheme (e.g. "tls",
	// "https"). Empty (the default) returns every scheme; set it when a service
	// exposes both plain and secure instances and this client should reach only
	// one. Only consulted when ServiceName is set. Field layout matches
	// starter-redigo.
	Scheme string `value:"${scheme:=}"`

	// TLS configures an optional TLS connection to Redis. When TLS.Enabled is
	// false (the default) the client dials in plaintext. Field layout matches
	// starter-redigo so the two starters stay interchangeable.
	TLS security.TLSConfig `value:"${tls}"`

	// Ping enables the startup connectivity probe: when true the constructor
	// dials one connection and PINGs it, so a misconfigured address or an
	// unreachable server surfaces during startup rather than on the first
	// request (the redigo pool dials lazily, so without this a bad address is
	// only discovered once a command actually runs). Default is false: a backend
	// that is not up yet must not block the application from starting; set true
	// to restore fail-fast behaviour.
	//
	// The probe carries its OWN one-second budget (see cloud/redis): the
	// runtime health checker owns it there, and the startup ping inherits the
	// same evidence rule; that is why there is no `ping-timeout` key here.
	Ping bool `value:"${ping:=false}"`

	// Health controls whether the starter contributes a health.Indicator bean
	// (named redigo:<name>) for this instance (readiness/startup probes via
	// starter-actuator). On by default; set false to keep this instance out of
	// the aggregated health report, e.g. for a pool whose downtime must not pull
	// the pod out of rotation. When false, no indicator bean is registered for
	// this instance.
	Health bool `value:"${health:=true}"`
}
