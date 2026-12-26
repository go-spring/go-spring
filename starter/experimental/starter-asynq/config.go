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

package StarterAsynq

import (
	"time"

	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
	"go-spring.org/cloud/security"
)

// Config defines one Asynq instance (a Redis-backed task queue). One instance
// yields both a producer Client (enqueue) and — when server.enabled — a
// worker Server (dequeue + run), sharing the same Redis connection settings.
type Config struct {
	// Driver names the [Driver] bean that assembles this instance, selected by bean
	// name. An entry that does not set it inherits the family-level
	// `spring.asynq.default-driver` (set once for every entry — the form an
	// organization's baseline uses for "all our instances share a driver"); an
	// empty value means the single Driver bean in the container — fine while
	// the bundled [DefaultDriver] is the only one, an error once the
	// application contributes its own. Naming a bean that does not exist fails
	// construction.
	Driver string `value:"${driver:=${spring.asynq.default-driver:=}}"`

	// Addr is the Redis server address, "host:port". Required.
	Addr string `value:"${addr}" expr:"$ != ''"`

	// Username / Password authenticate against Redis ACL. Both optional.
	Username string `value:"${username:=}"`
	Password string `value:"${password:=}"`

	// DB is the Redis database index (default 0).
	DB int `value:"${db:=0}"`

	// TLS configures client-to-Redis TLS (security shared block).
	TLS security.TLSConfig `value:"${tls}"`

	// Concurrency is the maximum number of tasks the server processes
	// concurrently (default 10).
	Concurrency int `value:"${concurrency:=10}"`

	// Queues maps queue names to their priority weight; higher weight =
	// processed more often. Empty means the "default" queue at weight 1.
	Queues map[string]int `value:"${queues:=}"`

	// ShutdownTimeout is how long the server waits for in-flight tasks to
	// finish on shutdown before giving up.
	ShutdownTimeout time.Duration `value:"${shutdown-timeout:=8s}"`

	// Server controls whether the worker role is started for this instance.
	// It is off by default: a long-running worker is an opt-in, and most
	// processes only enqueue. See starter/DESIGN.md — starters do not
	// activate services the operator did not ask for.
	Server ServerConfig `value:"${server}"`

	// Health controls whether the starter contributes a health.Indicator bean
	// for this instance (readiness/startup probes via starter-actuator). On by
	// default; set false to keep this instance out of the aggregated health
	// report, e.g. for a backend whose downtime must not pull the pod out of
	// rotation.
	Health bool `value:"${health:=true}"`

	// The embedded [resilience.TimeoutRetry] is this instance's STATIC
	// timeout/retry baseline, seeded into the governance channel at
	// construction: the policy an enqueue runs under when the pushed document
	// names no rule for this label — a pushed rule always wins, so this is the
	// "set a sensible default in config, adjust urgently through governance"
	// split. A leg left unset adopts the family's conservative floor for it,
	// field-wise (see [resilience.Conservative]) — no budget leg ever stays
	// open. Keys: timeout, connect-timeout, retry.* — the same shape
	// [discovery.Addressing] uses for its shared block.
	resilience.TimeoutRetry
}

// ServerConfig controls the worker role.
type ServerConfig struct {
	// Enabled turns on the worker server (dequeue + run) for this instance.
	// Default false.
	Enabled bool `value:"${enabled:=false}"`
}
