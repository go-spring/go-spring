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

package cache

import (
	"context"
	"errors"
	"reflect"

	"go-spring.org/stdlib/errutil"
)

// Load is the read-through helper for a typed value in c: a hit is decoded and
// returned, a miss calls load, writes its result back and returns it.
//
// Concurrent misses for the same key are coalesced: one caller runs load, the
// others wait and share that result. The state lives on the [Cache] itself (see
// [New]), so every consumer of one cache bean joins the same flight, and there
// is no second object to construct or inject. This is in-flight coalescing
// only — no value is kept locally, so it is not a second cache tier; after the
// flight the value lives in the backend like any other entry.
//
// Scope is deliberately small, and the limits are part of the contract:
//
//   - Coalescing is per key, per Cache, per process. N replicas still race on
//     a cold key, one load each — cross-process stampede protection needs a
//     lease or lock in the backend, which this helper does not claim to be.
//   - The load runs under the first caller's context; every waiter shares its
//     outcome. A cancelled leader therefore fails the whole flight, and the
//     next call retries.
//   - A failed load writes nothing (no negative caching): the error goes to
//     every waiter and the next call tries again.
//   - The write after a successful load is best-effort: if the cache rejects
//     it, the loaded value is still returned. The cache's own observation
//     records the failed set; the value is simply not cached this time.
//   - A cached value that cannot be decoded is treated as a miss: it is
//     deleted and the source is queried again, so one corrupt entry cannot
//     fail every read of that key.
//   - There is no refresh-ahead: [ByteCache] exposes no remaining TTL, so
//     "refresh before expiry" cannot be decided here. Use [Load] when the
//     entry is actually missing.
//
// Callers of one key must agree on the codec: a flight encodes with the
// leader's options, while every waiter decodes with its own.
func Load[T any](ctx context.Context, c *Cache, key string, ttlSeconds int, load func(context.Context) (T, error), opts ...Option) (T, error) {
	var zero T
	if c == nil || c.flights == nil {
		return zero, errutil.Explain(nil, "cache: Load needs a Cache built by New")
	}
	cfg := c.configFor(opts)

	// Fast path: a hit never touches the flight group.
	switch b, err := c.GetBytes(ctx, key); {
	case err == nil:
		var v T
		if derr := cfg.codec.Unmarshal(b, &v); derr == nil {
			return v, nil
		}
		// A value that cannot be decoded is a miss, not an error: evict it and
		// reload from the source instead of failing every read on it.
		_ = c.Delete(ctx, key)
	case !errors.Is(err, ErrMiss):
		return zero, err
	}

	// The flight is keyed by type and key, so two value types sharing a cache
	// key string never join each other's flight.
	flightKey := reflect.TypeFor[T]().String() + "\x00" + key

	// The flight returns the encoded bytes, so every waiter decodes into its
	// own value and a result is shared without sharing a pointer.
	out, err, _ := c.flights.Do(flightKey, func() (any, error) {
		// Double-check: the key may have been filled between our miss and our
		// joining the flight (by the previous flight's Set, or another writer).
		if b, err := c.GetBytes(ctx, key); err == nil {
			var v T
			if cfg.codec.Unmarshal(b, &v) == nil {
				return b, nil
			}
			_ = c.Delete(ctx, key)
		} else if !errors.Is(err, ErrMiss) {
			return nil, err
		}

		v, err := load(ctx)
		if err != nil {
			return nil, err
		}
		b, err := cfg.codec.Marshal(v)
		if err != nil {
			return nil, errutil.Explain(err, "cache: encode %q", key)
		}
		// The store is best-effort: the source has answered, so a cache write
		// failure must not fail the read. The cache decorator already records
		// the failed set; the value simply is not cached this time.
		_ = c.SetBytes(ctx, key, b, ttlSeconds)
		return b, nil
	})
	if err != nil {
		return zero, err
	}
	var v T
	if err := cfg.codec.Unmarshal(out.([]byte), &v); err != nil {
		return v, errutil.Explain(err, "cache: decode %q", key)
	}
	return v, nil
}
