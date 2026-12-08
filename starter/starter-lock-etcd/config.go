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

package StarterLockEtcd

import (
	"time"

	StarterEtcd "go-spring.org/starter-etcd"
)

// Config binds one etcd-backed distributed-lock instance under
// spring.lock.<name>. The implementation is a VALUE of the instance
// (`backend=etcd`), not a segment of its key. Endpoints is required; every
// other field has a sensible default so a minimal configuration only needs the
// cluster address.
type Config struct {
	// Backend names this instance's implementation; only backend=etcd entries
	// are claimed by this starter.
	Backend string `value:"${backend}" expr:"$ == 'etcd'"`

	// Settings carries endpoints / username / password / dial-timeout / tls.*
	// plus the ping / ping-timeout startup probe and the health switch, bound
	// flat beside the capability's own keys.
	StarterEtcd.Settings

	// TTL is the lease duration attached to each acquired lock. When the
	// holder crashes the lease expires after roughly TTL and the lock becomes
	// available. etcd sessions use whole-second TTLs, so values below one
	// second are rounded up to one second.
	TTL time.Duration `value:"${ttl:=30s}"`

	// KeyPrefix is prepended to every lock key so multiple applications can
	// share one cluster without collisions. Trailing slashes are preserved.
	KeyPrefix string `value:"${key-prefix:=/lock/}"`
}
