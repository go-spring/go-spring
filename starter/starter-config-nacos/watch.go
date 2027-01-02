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

package StarterConfigNacos

import (
	"context"
	"strings"
	"sync"

	"github.com/nacos-group/nacos-sdk-go/v2/vo"
	"go-spring.org/cloud/actuator/refresh"
	"go-spring.org/cloud/observability/conf"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/randutil"
)

// watchCore owns the whole watch side of the provider: the listener
// generation context, the dedup set, and the change-to-refresh bridge.
// nacosCtrl embeds it and contributes the client cache and the load path.
// Nacos has no watch loop of its own: the SDK invokes the installed OnChange
// callback, so registration is the only machinery here.
type watchCore struct {
	mu      sync.Mutex
	tracker *refresh.Tracker
	// listened is the dedup set of registered listeners.
	listened map[string]struct{}

	// ctx is the listener generation: Close cancels it (and closes every
	// client, which stops the change callbacks) and mints the next generation
	// right away, so a registration after Close always finds a live one. The
	// callbacks carry the context and hand it to the refresh.
	ctx    context.Context
	cancel context.CancelFunc
}

func newWatchCore() watchCore {
	ctx, cancel := context.WithCancel(log.RootFields())
	return watchCore{
		tracker:  refresh.NewTracker("config"),
		listened: map[string]struct{}{},
		ctx:      ctx,
		cancel:   cancel,
	}
}

// Close cancels the listener generation and clears the dedup set.
func (w *watchCore) Close() {
	w.mu.Lock()
	w.cancel()
	w.ctx, w.cancel = context.WithCancel(log.RootFields())
	n := len(w.listened)
	w.listened = map[string]struct{}{}
	w.mu.Unlock()
	if n > 0 {
		log.Info(log.RootFields(), starterTag, "nacos listeners stopped")
	}
}

// sourceFields names the config entry a watch generation is bound to. Each log
// line of the watch — its registration, failure, and the root minted for a
// change event — carries this tuple explicitly.
func sourceFields(cs configSource) []log.Field {
	return []log.Field{
		log.String("servers", strings.Join(cs.Servers, ",")),
		log.String("data_id", cs.dataID),
		log.String("group", cs.group),
	}
}

// registerWatch installs the change listener for the source, deduplicated across
// repeated Load calls. The listener outlives this load, so it runs on the watch
// generation's context, not on the load's, and carries the source's identity
// fields — that is what lets its trigger name the data id without listing it
// again.
//
// The install is synchronous, so the listener is in place before Load reads the
// data id (a change landing right after that read must not be missed). The
// SDK's ListenConfig only rejects an empty DataId or Group, which parseSource
// rules out, so a failure is treated like the file provider's watch failure:
// log it once and give up hot-reload for this source.
func (w *watchCore) registerWatch(cli nacosClient, cs configSource) {
	lk := clientKey(cs) + "|" + cs.group + "|" + cs.dataID

	w.mu.Lock()
	if _, ok := w.listened[lk]; ok {
		w.mu.Unlock()
		return
	}
	w.listened[lk] = struct{}{}
	ctx := w.ctx
	w.mu.Unlock()

	if err := listen(ctx, cli, cs, w.tracker); err != nil {
		log.Error(ctx, starterTag, err, "nacos listen config failed; this source will not hot-reload", sourceFields(cs)...)
	}
}

// listen installs the change listener on the client, firing a full property
// refresh on every change. A canceled generation means the application is
// shutting down: the change is dropped instead of firing a refresh no one will
// consume (on a dead context, no less).
func listen(ctx context.Context, cli nacosClient, cs configSource, tracker *refresh.Tracker) error {
	return cli.ListenConfig(ctx, vo.ConfigParam{
		DataId: cs.dataID,
		Group:  cs.group,
		OnChange: func(namespace, group, dataId, data string) {
			if ctx.Err() != nil {
				return
			}
			// nacos hands the listener no change revision, so the group/data id
			// pair is the whole native identity available.
			rctx := log.RootFields(append(sourceFields(cs),
				log.String("trace_id", randutil.Hex(16)))...)
			log.Info(rctx, starterTag, "nacos config changed, triggering refresh")
			err := conf.Refresh(rctx, gs.RefreshProperties)
			tracker.Triggered(cs.display, err)
		},
	})
}
