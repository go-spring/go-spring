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

// This file is the CONSUMER half of ZooKeeper service discovery: the
// cloud/discovery Discovery backend serving snapshots of the instances the
// registry (registry.go) publishes. It is derived from the
// ${spring.discovery.<name>} entry (starter.go), bean named after the entry —
// there is no separate discovery config block. Freshness is
// internal: each resolved service gets a background watcher that keeps the
// cached snapshot current, so Resolve is a cheap read after the first call.
//
// Health is derived from znode liveness: an instance is an ephemeral znode
// owned by the registry's session (process death lets ZooKeeper remove it),
// so every node found under the service path is a live instance.

package StarterDiscoveryZookeeper

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/go-zookeeper/zk"
	"go-spring.org/cloud/discovery"
	"go-spring.org/log"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/goutil"
)

// normalizeBasePath trims trailing slashes so the service path has exactly one
// separator per level — the same normalization zkRegistry applies at
// construction.
func normalizeBasePath(p string) string {
	return strings.TrimRight(p, "/")
}

// zkDiscovery serves snapshots of service instances stored under one
// ZooKeeper base path. It implements [discovery.Discovery]. The first Resolve
// of a service seeds a per-service cache and starts a background watcher that
// keeps it current; later calls are in-memory reads.
type zkDiscovery struct {
	conn     *zk.Conn
	basePath string

	// done stops the background watchers and is the ONLY terminal signal they
	// take: the backend closes it before the shared session goes away, so a
	// watcher retires on that rather than inferring shutdown from a connection
	// error it cannot tell apart from a reconnect.
	done     chan struct{}
	doneOnce sync.Once

	// bgCtx is the application's context, the one the loops log against.
	// It only carries the log identity: done, not bgCtx, is what stops them.
	bgCtx context.Context

	// obs is the block's observability layer; it carries the identity (system,
	// center) every reported sync and log line is labelled with.
	obs discovery.Observer

	mu      sync.Mutex // guards entries
	entries map[string]*serviceEntry
}

// newZookeeperDiscovery builds the read half for one configured block over the
// block's shared session. The base path is normalized here, once, so every
// watcher and read agrees on it.
func newZookeeperDiscovery(bgCtx context.Context, c ZookeeperConfig, conn *zk.Conn, obs discovery.Observer) *zkDiscovery {
	return &zkDiscovery{
		conn:     conn,
		bgCtx:    bgCtx,
		basePath: normalizeBasePath(c.BasePath),
		done:     make(chan struct{}),
		obs:      obs,
		entries:  map[string]*serviceEntry{},
	}
}

// serviceEntry is the cached snapshot for one service name. eps holds the FULL
// (unfiltered) set; scheme narrowing happens per Resolve call.
type serviceEntry struct {
	mu     sync.Mutex // guards eps; held across the seed fetch so it runs once
	eps    []discovery.Endpoint
	seeded bool
}

// Close stops the background watchers. It is idempotent. It does NOT close the
// session: the registry reads through the same connection, and the backend
// that created it is what releases it (zkBackend.Close).
func (d *zkDiscovery) Close() {
	d.doneOnce.Do(func() { close(d.done) })
}

// servicePath returns the znode path holding name's instances:
// basePath + "/" + name — the layout zkRegistry.pathFor writes beneath.
func (d *zkDiscovery) servicePath(name string) string {
	return d.basePath + "/" + name
}

// entry returns (creating if needed) the cache entry for name.
func (d *zkDiscovery) entry(name string) *serviceEntry {
	d.mu.Lock()
	defer d.mu.Unlock()
	e, ok := d.entries[name]
	if !ok {
		e = &serviceEntry{}
		d.entries[name] = e
	}
	return e
}

// Resolve returns the current instance set for name. An ephemeral znode's
// existence is the health signal: ZooKeeper deletes it when the registry's
// session dies, so everything found is live. The first call pays the seed
// fetch (an SDK call unbounded by ctx) and starts the background watcher;
// later calls read the cache.
func (d *zkDiscovery) Resolve(ctx context.Context, name string) ([]discovery.Endpoint, error) {
	e := d.entry(name)
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.seeded {
		eps, err := d.fetch(ctx, d.servicePath(name))
		if err != nil {
			d.obs.Synced(ctx, name, err)
			return nil, errutil.Explain(err, "discovery-zookeeper: list %q failed", name)
		}
		e.eps, e.seeded = eps, true
		// The seed is this service's first confirmed snapshot; reporting it
		// starts the freshness clock before any watch event arrives.
		d.obs.Synced(ctx, name, nil)
		goutil.Go(d.bgCtx, func(ctx context.Context) { d.watchLoop(name, e) }, goutil.InheritCancel)
	}
	eps := e.eps
	return eps, nil
}

// fetch reads the current instance set for path: the ephemeral children of the
// service directory, each carrying the instanceValue JSON the registry
// wrote. A missing directory (no instance registered yet) is an empty
// snapshot, not an error.
func (d *zkDiscovery) fetch(ctx context.Context, path string) ([]discovery.Endpoint, error) {
	_ = ctx // per-call ops below are unbounded reads against a live session
	children, _, err := d.conn.Children(path)
	if err != nil {
		if errors.Is(err, zk.ErrNoNode) {
			return []discovery.Endpoint{}, nil
		}
		return nil, err
	}
	vals := make(map[string][]byte, len(children))
	for _, child := range children {
		data, _, err := d.conn.Get(path + "/" + child)
		if err != nil {
			// A vanishing ephemeral node (its session just died) is one bad
			// child, not a broken snapshot.
			if errors.Is(err, zk.ErrNoNode) {
				continue
			}
			return nil, err
		}
		vals[child] = data
	}
	return valuesToEndpoints(ctx, d.obs, vals), nil
}

// watchLoop refreshes a service's cache on every ZooKeeper change below path
// until the backend closes. ChildrenW covers join/leave (including the
// ephemeral deletion on session expiry); a GetW armed on every child covers
// in-place payload rewrites (weight updates). A failed refresh keeps the stale
// snapshot — stale addresses are safer than none.
//
// A failed arm is retried at a fixed 5s interval, not with a backoff: nothing
// tells the loop that the ensemble is serving again, so it finds out by
// trying, and a growing wait would leave it at its cap just when the
// ensemble came back — the retry interval turned recovery latency.
func (d *zkDiscovery) watchLoop(name string, e *serviceEntry) {
	path := d.servicePath(name)
	for {
		// Arm the children watch first, then snapshot with GetW on every
		// child: events arriving between the two are re-read by the snapshot,
		// events after it fire a watch — no gap either way.
		_, _, childEv, err := d.conn.ChildrenW(path)
		if err != nil {
			// A connection-closed error means the ensemble dropped the session,
			// NOT that this watcher is done — the client reconnects on its own
			// and shutdown is signalled by done. Treating it as terminal is what
			// let a blip landing on this very call retire the watcher for good
			// while the registry (which watches session events) recovered and
			// re-registered, leaving the instance published but undiscoverable.
			//
			// Ensemble unreachable (or the directory gone): keep the stale
			// snapshot and retry arming later. Reported so the stale window is
			// visible rather than only living inside this retry loop.
			d.obs.Synced(d.bgCtx, name, err)
			log.Warn(d.bgCtx, starterTag, "discovery-zookeeper: arm watch failed (keeping stale snapshot; retrying)",
				log.String("system", d.obs.System()),
				log.String("center", d.obs.Center()),
				log.String("service", name),
				log.String("operation", "sync"),
				log.String("status", discovery.StatusOf(err)),
				log.String("path", path),
				log.Err(err))
			select {
			case <-d.done:
				return
			case <-time.After(5 * time.Second):
			}
			continue
		}
		getEvs := d.fetchWatches(name, e)

		select {
		case <-d.done:
			return
		case <-childEv:
		case <-firstEvent(getEvs):
		}
	}
}

// fetchWatches snapshots path's instances into e (armed with GetW so in-place
// payload rewrites fire too) and returns the armed watch channels.
//
// A child that vanishes mid-snapshot is one bad child, the same rule the seed
// fetch applies. Any other read failure means the snapshot is missing instances
// that are known to exist, so the previous snapshot is kept and the failure
// reported instead of publishing the short one: reporting it ok would reset the
// freshness clock and hide the loss behind a healthy-looking gauge, which is
// the one signal this side of the instrumentation has.
func (d *zkDiscovery) fetchWatches(name string, e *serviceEntry) []<-chan zk.Event {
	path := d.servicePath(name)
	children, _, err := d.conn.Children(path)
	if err != nil {
		d.obs.Synced(d.bgCtx, name, err)
		log.Warn(d.bgCtx, starterTag, "discovery-zookeeper: list failed (keeping stale snapshot)",
			log.String("system", d.obs.System()),
			log.String("center", d.obs.Center()),
			log.String("service", name),
			log.String("operation", "sync"),
			log.String("status", discovery.StatusOf(err)),
			log.String("path", path),
			log.Err(err))
		return nil
	}
	vals := make(map[string][]byte, len(children))
	var evs []<-chan zk.Event
	var readErr error
	for _, child := range children {
		data, _, ev, err := d.conn.GetW(path + "/" + child)
		if err != nil {
			if errors.Is(err, zk.ErrNoNode) {
				// The ephemeral node's session died between Children and GetW.
				continue
			}
			readErr = err
			continue
		}
		vals[child] = data
		evs = append(evs, ev)
	}
	if readErr != nil {
		d.obs.Synced(d.bgCtx, name, readErr)
		log.Warn(d.bgCtx, starterTag, "discovery-zookeeper: refresh failed (keeping stale snapshot)",
			log.String("system", d.obs.System()),
			log.String("center", d.obs.Center()),
			log.String("service", name),
			log.String("operation", "sync"),
			log.String("status", discovery.StatusOf(readErr)),
			log.String("path", path),
			log.Err(readErr))
		// The watches already armed stay live, so the next change re-runs this.
		return evs
	}
	eps := valuesToEndpoints(d.bgCtx, d.obs, vals)
	e.mu.Lock()
	e.eps = eps
	e.mu.Unlock()
	d.obs.Synced(d.bgCtx, name, nil)
	return evs
}

// firstEvent folds n armed watch channels into one that yields whichever
// fires first. The send is non-blocking into a capacity-1 buffer, so exactly
// one delivery wins and the losing goroutines exit as soon as their own watch
// fires (or the channel closes) instead of blocking forever. A nil return
// blocks in select — the correct "nothing armed" case when no child exists.
func firstEvent(evs []<-chan zk.Event) <-chan zk.Event {
	if len(evs) == 0 {
		return nil
	}
	out := make(chan zk.Event, 1)
	for _, ev := range evs {
		goutil.Go(log.RootFields(), func(ctx context.Context) {
			if e, ok := <-ev; ok {
				select {
				case out <- e:
				default:
				}
			}
		}, goutil.InheritCancel)
	}
	return out
}

// valuesToEndpoints maps one snapshot's znode payloads to discovery endpoints,
// decoding the instanceValue JSON the registry writes. Every node found is
// healthy (ephemeral liveness) and enabled (the registry has no disabled
// state); the payload's scheme field carries transport selection.
func valuesToEndpoints(ctx context.Context, obs discovery.Observer, vals map[string][]byte) []discovery.Endpoint {
	eps := make([]discovery.Endpoint, 0, len(vals))
	for name, data := range vals {
		var v instanceValue
		if err := json.Unmarshal(data, &v); err != nil {
			// A malformed payload is one bad registration.Instance, not a broken snapshot.
			log.Warn(ctx, starterTag, "discovery-zookeeper: skip malformed instance payload",
				log.String("system", obs.System()),
				log.String("center", obs.Center()),
				log.String("node", name),
				log.Err(err))
			continue
		}
		eps = append(eps, discovery.Endpoint{
			Addr:     v.Addr,
			Scheme:   v.Scheme,
			Weight:   v.Weight,
			Healthy:  true,
			Zone:     v.Zone,
			Metadata: withVersion(v.Metadata, v.Version),
		})
	}
	sort.Slice(eps, func(i, j int) bool { return eps[i].Addr < eps[j].Addr })
	return eps
}

// metaKeyVersion is this backend's metadata key for the version attribute: it
// folds the payload's version field into the metadata map consumers route on.
const metaKeyVersion = "version"

// withVersion surfaces the payload's version field through the metadata map
// consumers route on, copying only when something must be added.
func withVersion(md map[string]string, version string) map[string]string {
	if version == "" {
		return md
	}
	out := make(map[string]string, len(md)+1)
	for k, v := range md {
		out[k] = v
	}
	out[metaKeyVersion] = version
	return out
}
