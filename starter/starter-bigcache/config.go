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
// ${spring.bigcache}.* and the Driver selection key.

package StarterBigCache

import (
	"time"

	"go-spring.org/stdlib/errutil"
)

// Config defines BigCache in-memory cache configuration. BigCache is a purely
// in-process cache, so there is no address or connection pool to configure —
// only sizing and eviction knobs.
type Config struct {
	// Driver names the [Driver] bean that builds this instance, selected by bean
	// name. An entry that does not set it inherits the family-level
	// `spring.bigcache.default-driver` (set once for every entry — the form an
	// organization's baseline uses for "all our instances share a driver"); an
	// empty value means the single Driver bean in the container — fine while
	// the bundled [DefaultDriver] is the only one, an error once the
	// application contributes its own. Naming a bean that does not exist fails
	// construction.
	Driver string `value:"${driver:=${spring.bigcache.default-driver:=}}"`

	// Shards is the number of cache shards, must be a power of two.
	Shards int `value:"${shards:=1024}"`

	// LifeWindow is how long an entry may live before it is considered stale.
	LifeWindow time.Duration `value:"${life-window:=10m}" expr:"int($) >= 0"`

	// CleanWindow is the interval between background evictions of stale entries.
	// 0 disables the background cleaner.
	CleanWindow time.Duration `value:"${clean-window:=1m}" expr:"int($) >= 0"`

	// MaxEntriesInWindow is the expected number of entries within LifeWindow,
	// used only to pre-allocate memory at startup.
	MaxEntriesInWindow int `value:"${max-entries-in-window:=600000}" expr:"$ >= 0"`

	// MaxEntrySize is the expected maximum size of a single entry in bytes,
	// used only to pre-allocate memory at startup.
	MaxEntrySize int `value:"${max-entry-size:=500}" expr:"$ >= 0"`

	// HardMaxCacheSize is the hard memory limit in MB, 0 means unlimited.
	HardMaxCacheSize int `value:"${hard-max-cache-size:=0}" expr:"$ >= 0"`

	// StatsEnabled records per-key hit/miss statistics. It is on by default,
	// unlike bigcache's own DefaultConfig, because the bigcache.hits / misses /
	// delete_hits / delete_misses / collisions gauges read exactly this: with it
	// off they are exported as a constant zero, and a dashboard showing no hits
	// would mean the counter is off rather than that the cache is cold. Turning
	// it off trades those counters — and KeyMetadata() — for the per-key
	// bookkeeping bigcache keeps alongside the cache while it is on.
	StatsEnabled bool `value:"${stats-enabled:=true}"`
}

// Validate rejects a shard count bigcache cannot split into. The constraint is
// field-local but not expressible as a per-field expr (expr has no bitwise
// operator), so it falls back to the object-level check — still at bind time,
// before the driver reaches bigcache.New.
func (c Config) Validate() error {
	if c.Shards <= 0 || c.Shards&(c.Shards-1) != 0 {
		return errutil.Explain(nil, "bigcache: shards must be a positive power of two, got %d", c.Shards)
	}
	return nil
}
