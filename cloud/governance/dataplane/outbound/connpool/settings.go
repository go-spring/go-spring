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

// settings.go is the user-facing pool vocabulary: the ONE settings block every
// pooled starter binds as its `pool` config block. The words live here, with
// the pool implementation that defines them, so the starters cannot drift —
// whether a knob takes effect under a given driver is the driver's business
// (a driver with a native pool maps what it can and ignores the rest).

package connpool

import "time"

// Settings is the shared connection-pool block a pooled starter embeds as its
// `pool` key: the ceiling, the idle depth, and the two lifetimes every pool
// understands. The defaults are the family's, chosen once: a starter that
// maps a knob onto a driver option passes it verbatim; one whose driver has
// no counterpart ignores it. MaxActive and MaxIdle match the [PoolConfig]
// zero-value defaults (pool.go).
type Settings struct {
	// MaxActive is the ceiling on connections the pool may hold at once —
	// per endpoint under the family's own pool, pool-wide under a driver
	// whose native pool is endpoint-agnostic. A driver that can cap
	// connections applies it; one without the knob ignores the key.
	MaxActive int `value:"${max-active:=10}" expr:"int($) >= 0"`

	// MaxIdle is the depth of the idle stack: how many released connections
	// stay parked for reuse. Parked beyond it are closed. A driver that has
	// an idle-depth knob applies it; one without the knob ignores the key.
	MaxIdle int `value:"${max-idle:=5}" expr:"int($) >= 0"`

	// MaxLifetime is how long a connection may serve before it is retired —
	// its TOTAL age, not how long it has sat idle: a connection under constant
	// load is rotated too, which is what keeps a failover, restart or
	// discovery update from leaving a stale connection serving. The family's
	// pool enforces it on release and on reuse; a driver with a native reuse
	// cap maps it onto that, while a driver with no lifetime knob ignores the
	// key. Shorter values make traffic switching during discovery updates
	// smoother. 0 disables the cap.
	MaxLifetime time.Duration `value:"${max-lifetime:=2m}" expr:"int($) >= 0"`
}
