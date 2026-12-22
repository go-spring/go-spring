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

// Package StarterConfigFile integrates local filesystem configuration as
// hot-reloadable configuration sources for Go-Spring. One blank-import registers
// two providers that share a single watch + refresh bridge:
//
//   - "file-watch" (filewatch.go) — one configuration document per import (a
//     ConfigMap key holding application.yaml), parsed by extension. Layered
//     overrides compose via spring.config.import order; it never merges a directory.
//   - "configtree" (configtree.go) — a directory of scalar key files (a Secret /
//     env-style ConfigMap mount). Each leaf file maps to one property keyed by
//     its dotted relative path, valued by its unparsed content.
//
// Both watch the parent directory (never the file itself), so the kubelet's
// atomic "..data" symlink swap on a Kubernetes ConfigMap/Secret update is
// detected and turned into a live property refresh without a restart.
//
// This starter covers local file/volume watching only. Remote configuration
// centers (Nacos, etcd, Consul) are separate starters.
package StarterConfigFile

import (
	"context"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"
	"go-spring.org/cloud/actuator/refresh"
	"go-spring.org/cloud/observability/conf"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/randutil"
)

var starterTag = log.RegisterAppTag("config", "file")

// watchCore is the machinery both providers embed: the watched directories
// plus the change-to-refresh bridge. The per-provider controllers
// (fileWatchCtrl in file.go, configTreeCtrl in configtree.go) read
// config; ensureWatch/watchLoop deliver change events; watchLoop fans
// them out into a full application property refresh via the
// gs.RefreshProperties package-level facade — no bean wiring needed. Close
// stops every watcher, which is how both controllers satisfy
// conf/provider.Provider.
type watchCore struct {
	mu       sync.Mutex
	watchers map[string]*fsnotify.Watcher // directory -> its watcher
	tracker  *refresh.Tracker
	// sources maps a watched directory to the sources whose imports rely on it,
	// so a change event can be attributed to the source(s) that fired the
	// refresh it triggers.
	sources map[string]map[string]struct{}
}

func newWatchCore() watchCore {
	return watchCore{
		watchers: map[string]*fsnotify.Watcher{},
		tracker:  refresh.NewTracker("config"),
		sources:  map[string]map[string]struct{}{},
	}
}

// Close stops every watcher. A Load that follows re-arms watchCore: ensureWatch
// finds the directory absent from the set and starts a fresh watcher.
func (c *watchCore) Close() {
	c.mu.Lock()
	watchers := c.watchers
	c.watchers = map[string]*fsnotify.Watcher{}
	c.mu.Unlock()

	for _, w := range watchers {
		if err := w.Close(); err != nil {
			log.Warn(context.Background(), starterTag, "closing file watcher failed",
				log.Err(err))
		}
	}

	if len(watchers) > 0 {
		log.Info(context.Background(), starterTag, "file watchers stopped")
	}
}

// ensureWatch starts a background directory watcher for dir, deduplicated so
// repeated Load calls (startup + every refresh) do not stack watchers on the
// same directory. Watching is best-effort: if a watcher cannot be created,
// startup still succeeds with a static snapshot, only losing hot-reload.
func (c *watchCore) ensureWatch(ctx context.Context, dir, source string) {
	c.mu.Lock()
	if c.sources[dir] == nil {
		c.sources[dir] = map[string]struct{}{}
	}
	c.sources[dir][source] = struct{}{}
	if _, ok := c.watchers[dir]; ok {
		c.mu.Unlock()
		return
	}

	w, err := fsnotify.NewWatcher()
	if err != nil {
		c.mu.Unlock()
		log.Warn(ctx, starterTag, "create file watcher failed, hot-reload disabled for it (static snapshot kept)",
			log.String("dir", dir), log.Err(err))
		return
	}
	if err = w.Add(dir); err != nil {
		_ = w.Close()
		c.mu.Unlock()
		log.Warn(ctx, starterTag, "watch directory failed, hot-reload disabled for it (static snapshot kept)",
			log.String("dir", dir), log.Err(err))
		return
	}
	c.watchers[dir] = w
	c.mu.Unlock()

	// The loop needs to tell "Close closed me" (expected, stay quiet) from "the
	// watcher died on its own" (report): after Close the directory is gone from
	// the map, so its entry no longer being this watcher means Close did it.
	go watchLoop(w, func() bool {
		c.mu.Lock()
		defer c.mu.Unlock()
		return c.watchers[dir] == w
	}, c.tracker, func(eventPath string) []string {
		return c.eventSources(dir, eventPath)
	})
}

// eventSources names the sources a change event in dir belongs to: the source
// whose own path the event names, when there is one (a file save), otherwise
// every source watching that directory (an atomic rename or the "..data"
// symlink swap).
func (c *watchCore) eventSources(dir, eventPath string) []string {
	c.mu.Lock()
	defer c.mu.Unlock()

	sources := c.sources[dir]
	if _, ok := sources[eventPath]; ok {
		return []string{eventPath}
	}
	out := make([]string, 0, len(sources))
	for s := range sources {
		out = append(out, s)
	}
	return out
}

// settleDelay is how long the event stream must be quiet before a burst of
// events is refreshed as one change.
const settleDelay = 100 * time.Millisecond

// watchLoop drains a watcher's events and triggers a full application property
// refresh on any change. It intentionally reacts to every event rather than
// filtering by file name: a Kubernetes ConfigMap/Secret update surfaces as a
// CREATE/RENAME on the "..data" symlink (not on the individual key files).
// The events of one update arrive within a few milliseconds of each other, so
// a burst is settled first and refreshed once, after the last of them: a
// refresh triggered by the first event would read a half-finished swap.
func watchLoop(w *fsnotify.Watcher, isCurrent func() bool, tracker *refresh.Tracker, sourcesOf func(eventPath string) []string) {
	for {
		select {
		case e, ok := <-w.Events:
			if ok {
				e = settle(w.Events, e)
				// Stamp the trigger with the change's identity (which path changed)
				// so the refresh records logged and metered by conf.Refresh
				// carry what this round is about. fsnotify hands over no revision, so
				// the event name is all the identity available; a Kubernetes ConfigMap
				// update surfaces here as the "..data" symlink.
				ctx := log.RootFields(
					log.String("trace_id", randutil.Hex(16)),
					log.String("path", e.Name),
					log.String("op", e.Op.String()))
				log.Info(ctx, starterTag, "watched file changed, triggering refresh")
				err := conf.Refresh(ctx, func(ctx context.Context) error {
					return gs.RefreshProperties(ctx)
				})
				for _, s := range sourcesOf(e.Name) {
					tracker.Triggered(s, err)
				}
				continue
			}
		case err, ok := <-w.Errors:
			if ok {
				log.Warn(context.Background(), starterTag, "file watcher error", log.Err(err))
				continue
			}
		}
		// Falling out of the select means one of the channels closed. Close
		// closing this watcher is the expected path and returns quietly; a
		// channel closing while the watcher is still registered means hot-reload
		// died on its own, and a silent exit there would hide it until restart.
		if isCurrent() {
			err := errutil.Explain(nil, "file watcher closed unexpectedly")
			log.Error(context.Background(), starterTag, err, "file watcher closed; hot-reload is disabled until restart")
		}
		return
	}
}

// settle drains the events that follow first until none arrives for
// settleDelay, returning the last one seen (first when nothing follows).
func settle(events <-chan fsnotify.Event, first fsnotify.Event) fsnotify.Event {
	for {
		select {
		case e, ok := <-events:
			if !ok {
				return first
			}
			first = e
		case <-time.After(settleDelay):
			return first
		}
	}
}
