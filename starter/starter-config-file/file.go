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

// This file implements the "file-watch" provider: a single hot-reloadable
// configuration document. Each import accepts exactly one file, parsed by
// extension (delegated to the shared conf reader registry). Use it for a whole
// configuration document — e.g. a Kubernetes ConfigMap/Secret key that carries
// an application.yaml. For layered overrides, declare one file-watch import per
// file in priority order (later imports win), the same way spring.config.import
// composes every other source. file-watch does NOT merge a directory — use the
// sibling "configtree" provider for a directory of scalar key files.

package StarterConfigFile

import (
	"context"
	"os"
	"path/filepath"

	"go-spring.org/cloud/actuator/refresh"
	"go-spring.org/log"
	"go-spring.org/spring/conf/reader"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/flatten"
)

// fileWatchCtrl is the "file-watch" provider: one configuration document per
// import, parsed by extension. It embeds watchCore for the shared watch +
// refresh bridge.
type fileWatchCtrl struct {
	watchCore
}

func newFileWatchCtrl() *fileWatchCtrl {
	return &fileWatchCtrl{watchCore: newWatchCore()}
}

// Reports implements refresh.Reporter: the source rows recorded by Load and
// updated by the change watcher.
func (c *fileWatchCtrl) Reports() []refresh.Report { return c.tracker.Reports() }

// Load implements conf/provider.Provider. It reads a single configuration file
// (format detected by extension via the shared conf reader registry) and
// installs a watcher on its parent directory that triggers an application
// property refresh on change.
func (c *fileWatchCtrl) Load(ctx context.Context, optional bool, source string, _ flatten.Storage) (map[string]string, error) {
	path := source
	if path == "" {
		err := errutil.Explain(nil, "file-watch: missing path")
		c.tracker.Record(path, "", err)
		return nil, err
	}

	log.Debug(ctx, starterTag, "loading file-watch config", func() []log.Field {
		return []log.Field{log.String("dir", path)}
	})

	// Watch the parent directory, never the file itself: Kubernetes updates a
	// ConfigMap/Secret mount by writing a fresh timestamped directory and
	// atomically renaming the "..data" symlink, and common editors save by
	// atomic rename too. In both cases the file's inode changes, so a per-file
	// inotify watch would be left on a stale inode after the first update.
	// Watching the directory keeps hot-reload working across the swap. Install
	// the watcher before the stat so a missing optional file that appears later
	// still triggers a refresh.
	c.ensureWatch(ctx, filepath.Dir(path), path)

	info, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) && optional {
			c.tracker.Record(path, "", nil)
			log.Warn(ctx, starterTag, "skip optional config path not found", log.String("dir", path))
			return nil, nil
		}
		err = errutil.Explain(err, "file-watch: stat %s failed", path)
		c.tracker.Record(path, "", err)
		log.Error(ctx, starterTag, err, "stat failed", log.String("dir", path))
		return nil, err
	}

	if info.IsDir() {
		err := errutil.Explain(nil, "file-watch expects a single file, got directory %s (a directory of scalar key files belongs to the configtree provider)", path)
		c.tracker.Record(path, "", err)
		log.Error(ctx, starterTag, err, "file-watch expects a single file, got a directory", log.String("dir", path))
		return nil, err
	}

	m, err := loadFromFile(ctx, path)
	c.tracker.Record(path, refresh.MapVersion(m), err)
	return m, err
}

// loadFromFile reads the file once and parses it into flattened properties.
// Format is detected by extension through the shared conf reader registry, so
// there is no per-provider format map to maintain. The caller installs the
// watcher before calling it, so a change landing right after the read is not
// missed.
func loadFromFile(ctx context.Context, path string) (map[string]string, error) {
	parsed, err := reader.ReadFile(path)
	if err != nil {
		return nil, errutil.Explain(err, "file-watch: read %s failed", path)
	}
	m := flatten.Flatten(parsed)
	log.Info(ctx, starterTag, "load file-watch config success", log.String("dir", path))
	return m, nil
}
