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

// Package StarterBigCache provides an in-process cache backed by
// github.com/allegro/bigcache/v3. Blank-importing this package registers, per
// entry under the "spring.bigcache" prefix, a *Cache bean named after the entry
// and a lazy cache.Cache bean named "bigcache:<name>" for the cloud/cache
// abstraction.
//
// [Config] is the per-entry block: shard count, life-window and clean-window,
// the pre-allocation hints, hard-max-cache-size and stats-enabled. There is no
// address to configure, because the cache lives in this process. An entry's
// "driver" key names the [Driver] bean that builds the instance; the bundled
// [DefaultDriver] is registered unconditionally, and
// "spring.bigcache.default-driver" is the family-level default for that key.
//
// [Cache] wraps the raw *bigcache.BigCache privately. Get, Set and Delete run
// through an [InnerCache] chain that emits the operation's metrics; the rest of
// the raw surface (Len, Capacity, Stats, KeyMetadata, Iterator) is delegated
// as-is. Values are []byte, and life-window is one TTL for the whole instance.
// No governance applies: an in-process cache has no external dependency to
// protect, so it takes no *outbound.Runtime and writes no access log.
package StarterBigCache

import (
	"context"

	"go-spring.org/cloud/cache"
	"go-spring.org/spring/conf"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/starter"
	"go-spring.org/stdlib/flatten"
)

func init() {
	// Component declares what this starter contributes.
	starter.Component("bigcache",
		starter.Kind("bigcache"),
		starter.Claims("${spring.bigcache}", ""),
		starter.Config[Config](),
	)
	// The bundled driver is a DEFAULT bean, not a nil fallback: it is registered
	// unconditionally, so the ctor below can require one — under gs the Driver
	// is never nil. Which Driver an instance uses is the config's call: an
	// application that contributes its own names it in the entry's ${driver}
	// key; nothing is displaced implicitly.
	gs.Provide(func(obs Observer) Driver { return DefaultDriver{Observe: obs} }).Name("DefaultDriver")

	// Register multiple BigCache instances as a group, one per entry under
	// "${spring.bigcache}". A gs.Module is used so each
	// instance's name is available to label its OTel metrics - and to attach
	// the file:line of this registration to the bean for diagnostics.
	//
	// BigCache spawns a background eviction goroutine, so Close must be called
	// on shutdown to release it - the destroy callback handles that.
	gs.Module(gs.OnProperty("spring.bigcache"), func(ctx context.Context, r gs.BeanProvider, p flatten.Storage) error {
		// `default-driver` is the one family-level key beside the entries: hidden
		// from the binder through this Storage view, it reaches the entries as
		// the `driver` tag's default.
		p = flatten.WithoutMapKeys(p, "spring.bigcache", []string{"default-driver"})
		return conf.BindEach(p, "${spring.bigcache}", func(name string, c Config) error {
			// IndexArg places name (index 1) and c (index 2) explicitly, and
			// index 0 (context.Context) is bound to the startup context by
			// gs.ContextArg() - the documented pattern for a ctor whose first
			// param is the startup context. The Driver param (index 3) is selected by the entry's ${driver} key:
			// unset → the single Driver bean (an error when more than one is
			// registered — then name the one to use); set → that bean name, and
			// naming a bean that does not exist fails loud.
			r.Provide(newClient, gs.IndexArg(0, gs.ContextArg()),
				gs.IndexArg(1, gs.ValueArg(name)),
				gs.IndexArg(2, gs.ValueArg(c)),
				gs.IndexArg(3, gs.TagArg(c.Driver)),
				// No governance beans are injected: bigcache is in-process, so there
				// is no policy a rule could apply and no emitter to declare to. See
				// [NewCache].
			).Name(name).Destroy((*Cache).Close)

			// Expose this instance as a cache.Cache (the adapter lives in
			// this package's bytecache.go). Named "bigcache:<name>" — cache.Cache
			// is a shared type across backend starters, so the prefix keeps the
			// (name, type) key unique. Un-injected, the bean never instantiates.
			r.Provide(func(c *Cache, obs cache.Observer) (*cache.Cache, error) {
				return cache.New(NewByteCache(c), cache.WithObserver(obs))
			}, gs.TagArg(name)).Name("bigcache:" + name)
			return nil
		})
	})
}

// newClient creates a new BigCache instance from the provided configuration. The
// Driver returns it complete — identity fixed and observability installed, by
// [NewCache] — so nothing here patches it afterwards.
func newClient(ctx context.Context, name string, c Config, d Driver) (*Cache, error) {
	// The error is returned as the driver produced it: attribution belongs to
	// the layer that ran the failing step (see [Driver]), and the container
	// adds the bean name and this registration's file:line on top.
	client, err := d.CreateClient(ctx, name, c)
	if err != nil {
		return nil, err
	}
	// The Driver returned the cache complete — identity and observation both
	// applied while it was built. There is no Init hook and nothing runs after
	// this: the bean is finished when the ctor returns.
	return client, nil
}
