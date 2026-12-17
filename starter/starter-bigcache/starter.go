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

package StarterBigCache

import (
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
	gs.Provide(func(obs Observer) Driver { return DefaultDriver{Observe: obs} }).Name("bigcache.driver")

	// Register multiple BigCache instances as a group, one per entry under
	// "${spring.bigcache}". A gs.Module (rather than gs.Group) is used so each
	// instance's name is available to label its OTel metrics - and to attach
	// the file:line of this registration to the bean for diagnostics.
	//
	// BigCache spawns a background eviction goroutine, so Close must be called
	// on shutdown to release it - the destroy callback handles that.
	gs.Module(gs.OnProperty("spring.bigcache"), func(r gs.BeanProvider, p flatten.Storage) error {
		// `default-driver` is the one family-level key beside the entries: hidden
		// from the binder through this Storage view, it reaches the entries as
		// the `driver` tag's default. `${spring.bigcache:=}`: a baseline that sets it
		// for every app must not fail the apps that have no entry at all.
		p = flatten.WithoutMapKeys(p, "spring.bigcache", []string{"default-driver"})
		return conf.BindEach(p, "${spring.bigcache:=}", func(name string, c Config) error {
			// IndexArg places name (index 1) and c (index 2) explicitly, leaving
			// index 0 (*gs.ContextProvider) to be autowired - the documented
			// pattern for a ctor whose first param is ContextProvider. The
			// Driver param (index 3) is selected by the entry's ${driver} key:
			// unset → the single Driver bean (an error when more than one is
			// registered — then name the one to use); set → that bean name, and
			// naming a bean that does not exist fails loud.
			r.Provide(newClient,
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
func newClient(ctx *gs.ContextProvider, name string, c Config, d Driver) (*Cache, error) {
	// The error is returned as the driver produced it: attribution belongs to
	// the layer that ran the failing step (see [Driver]), and the container
	// adds the bean name and this registration's file:line on top.
	client, err := d.CreateClient(ctx.Context, name, c)
	if err != nil {
		return nil, err
	}
	// The Driver returned the cache complete — identity and observation both
	// applied while it was built. There is no Init hook and nothing runs after
	// this: the bean is finished when the ctor returns.
	return client, nil
}
