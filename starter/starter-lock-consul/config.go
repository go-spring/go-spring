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
	// tls.* plus the ping / ping-timeout startup probe, bound flat beside the
	// capability's own keys. TLS.Enabled implies the https scheme unless a
	// non-http scheme is named.
	StarterConsul.Settings

	// TTL is the session TTL that Consul auto-renews behind api.Lock. Consul
	// requires it in the [10s, 86400s] range; values outside that range are
	// clamped per acquisition. Defaults to 30s.
	TTL time.Duration `value:"${ttl:=30s}"`

	// MonitorRetries is how many consecutive consistency-read failures the
	// leadership monitor rides out before reporting the lock lost. 0 (consul's
	// own default) makes a single transient error — e.g. a leader election —
	// close Lost() on a lock that is still held. Defaults to 5.
	MonitorRetries int `value:"${monitor-retries:=5}" expr:"$ >= 0"`

	// MonitorRetryTime is the delay between monitor retries. Defaults to 2s
	// (consul's DefaultMonitorRetryTime). Only consulted when MonitorRetries > 0.
	MonitorRetryTime time.Duration `value:"${monitor-retry-time:=2s}" expr:"int($) > 0"`

	// KeyPrefix is prepended to every lock key so that many applications can
	// share one Consul cluster without colliding on flat keys. Defaults to
	// "lock/".
	KeyPrefix string `value:"${key-prefix:=lock/}"`
}
