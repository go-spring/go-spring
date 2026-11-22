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
// no counterpart drops it.
type Settings struct {
	// MaxActive is the ceiling on connections the pool may hold at once —
	// per endpoint under the family's own pool, pool-wide under a driver
	// whose native pool is endpoint-agnostic.
	MaxActive int `value:"${max-active:=10}" expr:"int($) >= 0"`

	// MaxIdle is the depth of the idle stack: how many released connections
	// stay parked for reuse. Parked beyond it are closed.
	MaxIdle int `value:"${max-idle:=5}" expr:"int($) >= 0"`

	// DialTimeout bounds one dial. It bounds the dial only — waiting for a
	// free slot is a wait knob, which drivers name differently and keep in
	// their own config.
	DialTimeout time.Duration `value:"${dial-timeout:=5s}" expr:"int($) >= 0"`

	// MaxLifetime is how long a connection may serve before it is retired on
	// release — under the family's own pool the idle-lifetime, under a driver
	// with a reuse cap the connection's max lifetime. Shorter values make
	// traffic switching during discovery updates smoother.
	MaxLifetime time.Duration `value:"${max-lifetime:=2m}" expr:"int($) >= 0"`

	// MetricsEnabled toggles this pool's metrics: whether the starter registers its
	// snapshot source with the family's [Observer]. It defaults to true —
	// the default Observer rides the globals starter-otel installs and is a
	// no-op without it, so leaving it on is the zero-config opt-in. It is a
	// hard per-pool kill switch, distinct from the GLOBAL observability.*
	// keys (which configure the access-log level shared across ALL client
	// starters). Per-command spans are the resilience layer's, never toggled
	// here.
	MetricsEnabled bool `value:"${metrics.enabled:=true}"`
}
