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

// client.go is the "resource entity" concept of this starter: the Cache wrapper
// bigcache instances are injected as, its lifecycle (NewCache/Close), the
// command surface (Get/Set/Delete — the three operations that carry business
// traffic, and the only three observed), and the delegations back to the raw
// cache.

package StarterBigCache

import (
	"context"

	"github.com/allegro/bigcache/v3"
	"go-spring.org/stdlib/errutil"
)

// Cache wraps a *bigcache.BigCache so Get/Set/Delete carry their semantic
// identity and emit the operation's metrics (see [ObsCache] — the observability
// lives in the chain, not in this struct). bigcache is an in-process heap cache
// with no network, so the durations are sub-microsecond - the value is per-key
// access visibility and a uniform signal vocabulary with the other client
// starters.
//
// No executor sits under these calls: nothing here reaches out, so there is no
// protection to apply and no access log worth writing. See [NewCache].
//
// Its exported surface is the three command methods and the delegated
// management methods; the chain behind them is private and reorganized with
// [Cache.SetCacheWrapper]. [NewCache] is the only way to build one, so a cache
// can never exist without its identity. The raw instance is private: running
// commands through it would bypass the observation layer.
//
// The type is exported because bigcache (unlike gorm) offers no
// hook/plugin extension point, so the only way to observe per-operation traffic
// is to hold the wrapper itself. Apps therefore inject *Cache rather than
// *bigcache.BigCache; [Driver.CreateClient] returns this type too, so a custom
// driver works with the same type the ecosystem sees.
type Cache struct {
	// chain is the chain the three business operations run through, installed
	// by [Cache.SetCacheWrapper]: wrap the current head in your own layer, or
	// replace the chain outright. By default it is the observability layer over
	// the raw cache, so the default path is always observed; a custom layer
	// keeps that by wrapping rather than discarding the head it found.
	// Rebuilding is a build-time move — write it before the cache takes
	// traffic, not racing it.
	chain InnerCache

	// client is the raw bigcache instance this cache bottoms out in, reached
	// only inside this package: the chain's tail and the management
	// delegations. It is NOT exported — running commands through it would
	// bypass the observation layer.
	client *bigcache.BigCache
}

// InnerCache is the three-operation seam the cache's internals are hollowed
// into: the business traffic bigcache carries, each call carrying its context.
// bigcache offers no hook or plugin point, so this interface is the ONLY way to
// modify what happens under [Cache.Get]/[Cache.Set]/[Cache.Delete].
//
// The default chain is the observability layer over a raw adapter, and
// [Cache.SetCacheWrapper] is where a custom layer goes: implement this
// interface (embed the head you are handed to inherit the methods you do not
// care about) and return your layer wrapping it. The chain under the layer keeps
// doing its job — the keys the layer rewrites are the keys the observation
// layer counts — which is usually the point of adding it.
//
// Release tears the chain down, layer by layer, and releaseRaw picks how far
// down: every layer takes away its OWN resources and passes the flag to the
// layer under it unchanged, and only the instance layer at the bottom acts on
// the flag — closing the raw cache when it is set. Release(false) is the
// shallow release — every layer's own cleanup, the instance left running;
// Release(true) is the full teardown, and [Cache.Close] is nothing but the
// head's Release(true). A custom layer therefore owns its cleanup — embedding
// the head you found inherits a Release that already covers the rest of the
// chain.
type InnerCache interface {
	// Get returns the value stored under key, or the raw cache's miss sentinel.
	Get(ctx context.Context, key string) ([]byte, error)
	// Set stores entry under key.
	Set(ctx context.Context, key string, entry []byte) error
	// Delete removes key from the cache.
	Delete(ctx context.Context, key string) error
	// Release releases the layer's own resources, then hands releaseRaw to the
	// layer under it.
	Release(releaseRaw bool) error
}

// RawCache adapts the raw bigcache instance to [InnerCache]: it is the tail of
// the default chain, discarding the context — bigcache's own API has none — and
// returning its errors verbatim. It is a plain adapter: no observability of its
// own lives here, and no resource but the instance itself. [NewRawCache] builds
// it.
type RawCache struct{ raw *bigcache.BigCache }

// NewRawCache wraps a raw bigcache instance as the [InnerCache] tail of a chain.
func NewRawCache(raw *bigcache.BigCache) *RawCache { return &RawCache{raw: raw} }

// Release closes the raw cache — and only with releaseRaw: the instance layer
// has no resource of its own, so the shallow release is a no-op and the
// instance keeps running. It is where a chain's teardown bottoms out; like
// bigcache's own close it is not idempotent (see [Cache.Close]).
func (r *RawCache) Release(releaseRaw bool) error {
	if !releaseRaw {
		return nil
	}
	return r.raw.Close()
}

func (r *RawCache) Get(_ context.Context, key string) ([]byte, error) { return r.raw.Get(key) }

func (r *RawCache) Set(_ context.Context, key string, entry []byte) error {
	return r.raw.Set(key, entry)
}

func (r *RawCache) Delete(_ context.Context, key string) error { return r.raw.Delete(key) }

// ObsCache is the observability layer of the default chain: it names each call,
// records the outcome against the process-wide counter, and reports the
// instance's statistics as gauges — all through the [statObserver] it holds,
// which is the whole of this cache's observability in one object. The layers
// below it know nothing of it. The next layer is whatever was under it when
// the chain was built; [NewObsCache] sets both.
type ObsCache struct {
	obs  *statObserver
	next InnerCache
}

// NewObsCache builds the observability layer over next, naming the instance
// instanceName — the label every signal it emits carries — and reporting the
// statistics of client, the instance layer the chain bottoms out in (gauges
// read its Len()/Stats()/Capacity(), which [InnerCache] does not carry, so it
// is passed explicitly).
//
// Building one registers, so an assembly that replaces a still-live head over
// the same instance MUST release that head first — [ObsCache.Release] with
// releaseRaw false is exactly that — or the instance is reported twice. The
// standard reorganization does not hit this: wrapping the current head adds a
// layer without building another ObsCache.
//
// The error is a rejected argument (an empty instanceName) — never the layers,
// which are only held, never touched here.
func NewObsCache(next InnerCache, raw *bigcache.BigCache, instanceName string) (*ObsCache, error) {
	return NewObsCacheWith(next, raw, instanceName, nil)
}

// NewObsCacheWith is the injection point for a custom [Observer]. A nil observer
// disables observation for this cache.
func NewObsCacheWith(next InnerCache, raw *bigcache.BigCache, instanceName string, obs Observer) (*ObsCache, error) {
	if err := errutil.RequireField("bigcache", "instance-name", instanceName); err != nil {
		return nil, err
	}
	return &ObsCache{obs: newStatObserverWith(raw, instanceName, obs), next: next}, nil
}

// Release hands the same releaseRaw to the layer under it: every layer
// self-cleans, and only the instance layer at the bottom acts on it to close
// the instance. This layer's statistics registration is not its to release —
// a replacement head's registration replaces it, and the observer ends every
// registration at shutdown.
func (o *ObsCache) Release(releaseRaw bool) error {
	return o.next.Release(releaseRaw)
}

func (o *ObsCache) Get(ctx context.Context, key string) ([]byte, error) {
	var b []byte
	err := o.obs.observe(ctx, opGet, func(context.Context) error {
		var err error
		b, err = o.next.Get(ctx, key)
		return err
	})
	return b, err
}

func (o *ObsCache) Set(ctx context.Context, key string, entry []byte) error {
	return o.obs.observe(ctx, opSet, func(context.Context) error {
		return o.next.Set(ctx, key, entry)
	})
}

func (o *ObsCache) Delete(ctx context.Context, key string) error {
	return o.obs.observe(ctx, opDelete, func(context.Context) error {
		return o.next.Delete(ctx, key)
	})
}

// NewCache builds a complete Cache — identity and observation — over a raw
// (already created) bigcache instance. client is normally the Driver's product;
// instanceName is the config entry's key and the label that keeps several caches
// in one process distinguishable.
//
// Everything is applied HERE, so a Cache cannot exist half-assembled: there is no
// Init step and nothing the container has to remember to call. No container
// facility is taken either — an in-process cache has nothing to protect, and
// nothing to declare to an emitter.
//
// The error is a rejected argument (an empty instanceName) — never the raw
// cache, which is already open and healthy when this is called. The caller owns
// that raw cache, so it must close it when this returns an error;
// [Driver.CreateClient] does.
func NewCache(client *bigcache.BigCache, instanceName string, obs Observer) (*Cache, error) {
	return NewCacheWithObserver(client, instanceName, obs)
}

// NewCacheWithObserver is the injection point for a custom [Observer]. A nil
// observer disables the metrics.
func NewCacheWithObserver(client *bigcache.BigCache, instanceName string, obs Observer) (*Cache, error) {
	if err := errutil.RequireField("bigcache", "instance-name", instanceName); err != nil {
		return nil, err
	}
	// The chain owns everything: the observability layer counts the calls and
	// reports the instance's statistics, the instance layer closes well, and
	// Close is nothing but the head's. The Cache itself holds no observability
	// of its own.
	tail := NewRawCache(client)
	o, err := NewObsCacheWith(tail, client, instanceName, obs)
	if err != nil {
		return nil, err
	}
	return &Cache{client: client, chain: o}, nil
}

// SetCacheWrapper installs wrap over the cache's chain from now on. wrap is
// handed the current head and must return a layer that delegates down to it.
//
// Build-time only: call it after the cache bean is constructed and before the
// first command.
func (c *Cache) SetCacheWrapper(wrap func(InnerCache) InnerCache) {
	c.chain = wrap(c.chain)
}

// Get returns the value stored under key through the chain.
func (c *Cache) Get(ctx context.Context, key string) ([]byte, error) { return c.chain.Get(ctx, key) }

// Set stores entry under key through the chain.
func (c *Cache) Set(ctx context.Context, key string, entry []byte) error {
	return c.chain.Set(ctx, key, entry)
}

// Delete removes key from the cache through the chain.
func (c *Cache) Delete(ctx context.Context, key string) error { return c.chain.Delete(ctx, key) }

// Close tears the cache down through its chain — the head's Release(true),
// layer by layer, observability registration first, raw cache last — because a
// close that skipped the chain would leave the gauge registration pinning a
// dead cache. It is also the gs destroy method, registered on the bean.
// bigcache's close is not idempotent (it closes a channel), so calling it
// twice panics.
func (c *Cache) Close() error { return c.chain.Release(true) }

// The methods below delegate to the raw cache. They exist because the raw cache
// is an unexported field, so nothing is promoted: every method the raw
// *bigcache.BigCache exposed is re-exposed here unchanged, except the three the
// command surface above overwrites with instrumented operations (Get/Set/Delete)
// and Close, which runs the chain. They are plain pass-throughs on purpose -
// only Get/Set/Delete are business traffic worth observing; these are
// introspection helpers.

// Len returns the number of entries in the cache.
func (c *Cache) Len() int { return c.client.Len() }

// Capacity returns the bytes allocated for the entries queues, summed over
// shards — the room the cache has, not what it is using (see [Cache.Len]).
func (c *Cache) Capacity() int { return c.client.Capacity() }

// Stats returns the cache's statistics.
func (c *Cache) Stats() bigcache.Stats { return c.client.Stats() }

// KeyMetadata returns how many times a cached resource was requested.
func (c *Cache) KeyMetadata(key string) bigcache.Metadata { return c.client.KeyMetadata(key) }

// Iterator returns an iterator over every EntryInfo in the cache.
func (c *Cache) Iterator() *bigcache.EntryInfoIterator { return c.client.Iterator() }
