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

// config.go holds the per-instance configuration bound under ${spring.ants}.*.

package StarterAnts

import (
	"time"

	"go-spring.org/stdlib/errutil"
)

// Config defines an ants goroutine-pool configuration. ants is a purely
// in-process worker pool, so there is no address or connection to configure —
// only sizing, scheduling, and shutdown knobs.
type Config struct {
	// Driver names the [Driver] bean that assembles this instance's pool,
	// selected by bean name. "?" (the default) injects the single Driver bean
	// by type when one is provided, nil otherwise, and createPool falls back
	// to the bundled [DefaultDriver]. Naming a bean that does not exist fails
	// construction.
	Driver string `value:"${driver:=?}"`

	// Size is the capacity of the pool, i.e. the maximum number of concurrent
	// workers. A value <= 0 means the pool is unbounded.
	Size int `value:"${size:=256}"`

	// ExpiryDuration is how long an idle worker may live before the periodic
	// purger reclaims it. Ignored when DisablePurge is true.
	ExpiryDuration time.Duration `value:"${expiry-duration:=1s}"`

	// PreAlloc pre-allocates memory for the worker queue when true, trading
	// startup cost for lower allocation churn under load. Requires Size > 0.
	PreAlloc bool `value:"${pre-alloc:=false}"`

	// MaxBlockingTasks is the maximum number of tasks allowed to block waiting
	// for a free worker when the pool is full. 0 means no limit.
	MaxBlockingTasks int `value:"${max-blocking-tasks:=0}" expr:"$ >= 0"`

	// Nonblocking makes Submit return ants.ErrPoolOverload immediately instead
	// of blocking when the pool is full. When true, MaxBlockingTasks is ignored.
	Nonblocking bool `value:"${nonblocking:=false}"`

	// DisablePurge keeps workers alive forever, disabling the background purge
	// goroutine. Useful for pools that stay busy and want to avoid churn.
	DisablePurge bool `value:"${disable-purge:=false}"`

	// ReleaseTimeout bounds how long shutdown waits for in-flight workers to
	// finish via ReleaseTimeout. 0 calls Release immediately without waiting.
	ReleaseTimeout time.Duration `value:"${release-timeout:=0s}"`
}

// Validate checks invariants that single-field expr tags cannot express
// (time.Duration bounds and cross-field rules). It is invoked automatically by
// conf.Bind during startup.
func (c Config) Validate() error {
	if c.ExpiryDuration < 0 {
		return errutil.Explain(nil, "ants: expiry-duration must be >= 0, got %s", c.ExpiryDuration)
	}
	if c.ReleaseTimeout < 0 {
		return errutil.Explain(nil, "ants: release-timeout must be >= 0, got %s", c.ReleaseTimeout)
	}
	if c.PreAlloc && c.Size <= 0 {
		return errutil.Explain(nil, "ants: pre-alloc requires size > 0, got %d", c.Size)
	}
	return nil
}
