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

package StarterLockConsul

import (
	"time"

	StarterConsul "go-spring.org/starter-consul"
)

// Config binds one Consul-backed distributed-lock instance under
// "spring.lock.<name>". The implementation is a VALUE of the
// instance, not a segment of its key: `backend=consul` is what makes this
// starter claim the entry, so the instance name stays a plain, backend-free
// identity. Every instance owns its own consul API client; two instances that
// need to share a client should not exist — declare one entry and inject it by
// name.
type Config struct {
	// Backend names this instance's implementation. Only entries declaring
	// `backend=consul` are claimed by this starter; the expression keeps a
	// mis-routed entry from being bound silently.
	Backend string `value:"${backend}" expr:"$ == 'consul'"`

	// Settings carries address / scheme / token / datacenter / namespace /
	// tls.*, bound flat beside the capability's own keys.
	// TLS.Enabled implies the https scheme unless a non-http scheme is named.
	StarterConsul.Settings

	// TTL is the session TTL that Consul auto-renews behind api.Lock. Consul
	// requires it in the [10s, 86400s] range; values outside that range are
	// clamped at startup. Defaults to 30s.
	TTL time.Duration `value:"${ttl:=30s}"`

	// Ping enables the startup connectivity probe: when true the constructor
	// probes the agent once and fails startup if it is unreachable, surfacing
	// misconfiguration early. Default is false: an
	// agent that is not up yet must not block the application from starting;
	// connectivity problems surface on first use instead. Set true to restore
	// fail-fast behaviour.
	Ping bool `value:"${ping:=false}"`

	// PingTimeout bounds the startup probe run by Ping. The 1500ms default
	// covers what ONE probe pays - dial, TLS handshake, auth and a trivial
	// request - so raise it only for a genuinely slow handshake; a server that
	// is not up yet is a reason to leave Ping off, not a longer wait.
	PingTimeout time.Duration `value:"${ping-timeout:=1500ms}" expr:"int($) > 0"`

	// KeyPrefix is prepended to every lock key so that many applications can
	// share one Consul cluster without colliding on flat keys. Defaults to
	// "lock/".
	KeyPrefix string `value:"${key-prefix:=lock/}"`
}
