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

package StarterLockRedis

import (
	"time"

	"go-spring.org/cloud/lock"
	"go-spring.org/stdlib/errutil"
)

// Config configures one Redis-backed [go-spring.org/spring/lock.Locker] instance
// bound under spring.lock.<name> (with `backend=redis`). It
// intentionally does not carry Redis
// connection details: locking reuses an existing family *gredis.Client bean
// registered by a redis starter (starter-redigo), so switching between
// share-a-cluster / dedicated-cluster topologies is a config-only change on the
// redis side.
type Config struct {
	// Backend names this instance's implementation; only backend=redis entries
	// are claimed by this starter.
	Backend string `value:"${backend}" expr:"$ == 'redis'"`

	// Client is the name of the *gredis.Client bean that backs this locker.
	// The bean must be provided by a redis starter (starter-redigo) under
	// spring.redis.<Client>.
	// Empty is a fail-fast configuration error — the starter refuses to boot
	// rather than silently falling back to a default instance.
	Client string `value:"${client}" expr:"$ != ''"`

	// TTL is the default lease duration handed to the lock package when a
	// caller does not override it via lock.WithTTL. The lock package clamps
	// zero/negative values to its own 30s default.
	TTL time.Duration `value:"${ttl:=30s}"`

	// RenewInterval is the default lease-refresh interval. Zero means "use
	// TTL/3" (the lock package default). A negative value disables auto-renew
	// so the lock expires strictly after TTL regardless of work duration. A
	// positive value must be shorter than TTL — the starter refuses to boot
	// otherwise, since the first refresh would arrive after the lease expired.
	RenewInterval time.Duration `value:"${renew-interval:=0}"`

	// RetryInterval is how often Acquire polls the backend while contended.
	RetryInterval time.Duration `value:"${retry-interval:=100ms}"`

	// KeyPrefix is prepended to every key before it hits Redis. Multiple
	// applications sharing a Redis instance use different prefixes to keep
	// their key spaces disjoint. Empty means keys are used as-is.
	KeyPrefix string `value:"${key-prefix:=}"`
}

// Validate runs at bind time, once per spring.lock.<name> entry.
func (c Config) Validate() error {
	// A starter-level renew interval that is not shorter than the lease would
	// first refresh only after the lease had already expired, so every
	// acquisition would be unrenewable. Zero means "use the package default
	// (TTL/3)" and a negative value disables auto-renew, so both are left
	// alone.
	//
	// It validates only this starter's own config. A per-call
	// lock.WithRenewInterval is the caller's to get right.
	o := lock.Resolve(lock.DefaultOptions{TTL: c.TTL, RenewInterval: c.RenewInterval})
	if o.RenewInterval > 0 && o.RenewInterval >= o.TTL {
		return errutil.Explain(nil,
			"lock-redis: renew-interval %s must be shorter than ttl %s", o.RenewInterval, o.TTL)
	}
	return nil
}
