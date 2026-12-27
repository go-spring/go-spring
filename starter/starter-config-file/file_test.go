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

package StarterConfigFile

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"go-spring.org/cloud/actuator/refresh"
)

func TestLoad_ParsesByExtension(t *testing.T) {
	ctl := newFileWatchCtrl()

	root := t.TempDir()
	path := filepath.Join(root, "app.properties")
	if err := os.WriteFile(path, []byte("a=1\nb=2\n"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}

	m, err := ctl.Load(context.Background(), false, path, nil)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if m["a"] != "1" || m["b"] != "2" {
		t.Errorf("got %#v, want a=1 b=2", m)
	}
}

func TestLoad_YamlNestedFlattened(t *testing.T) {
	ctl := newFileWatchCtrl()
	root := t.TempDir()
	path := filepath.Join(root, "app.yaml")
	if err := os.WriteFile(path, []byte("server:\n  port: 8080\n"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}

	m, err := ctl.Load(context.Background(), false, path, nil)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if m["server.port"] != "8080" {
		t.Errorf("got %#v, want server.port=8080", m)
	}
}

func TestLoad_UnsupportedExtensionErrors(t *testing.T) {
	ctl := newFileWatchCtrl()

	root := t.TempDir()
	path := filepath.Join(root, "readme.md") // no reader registered for .md
	if err := os.WriteFile(path, []byte("# hi"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	if _, err := ctl.Load(context.Background(), false, path, nil); err == nil {
		t.Fatalf("Load on .md must error")
	}
}

func TestLoad_EmptyPathErrors(t *testing.T) {
	ctl := newFileWatchCtrl()

	if _, err := ctl.Load(context.Background(), false, "", nil); err == nil {
		t.Fatalf("Load on empty path must error")
	}
}

func TestLoad_OptionalMissingReturnsNil(t *testing.T) {
	ctl := newFileWatchCtrl()

	m, err := ctl.Load(context.Background(), true, filepath.Join(t.TempDir(), "nope"), nil)
	if err != nil || m != nil {
		t.Fatalf("optional missing: m=%v err=%v", m, err)
	}
}

// watchCount reports how many watchers the core currently holds.
func watchCount(c *watchCore) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.watchers)
}

// TestCloseReleasesWatchersAndLoadRearms covers the provider lifecycle: Close
// must release every watcher (a shut-down app leaves nothing behind), and the
// next Load — a new application instance in the same process — must watch again.
func TestCloseReleasesWatchersAndLoadRearms(t *testing.T) {
	ctl := newFileWatchCtrl()
	root := t.TempDir()
	path := filepath.Join(root, "app.properties")
	if err := os.WriteFile(path, []byte("a=1\n"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}

	if _, err := ctl.Load(context.Background(), false, path, nil); err != nil {
		t.Fatalf("Load: %v", err)
	}
	if n := watchCount(&ctl.watchCore); n != 1 {
		t.Fatalf("after Load: %d watchers, want 1", n)
	}

	ctl.Close()
	if n := watchCount(&ctl.watchCore); n != 0 {
		t.Errorf("after Close: %d watchers, want 0", n)
	}

	if _, err := ctl.Load(context.Background(), false, path, nil); err != nil {
		t.Fatalf("Load after Close: %v", err)
	}
	if n := watchCount(&ctl.watchCore); n != 1 {
		t.Errorf("after Load following Close: %d watchers, want 1", n)
	}
	ctl.Close()
}

// TestLoadRecordsRefreshReport pins the refresh-report wiring: a successful
// Load records the path, the delivered version and a ready state; a missing
// required path is recorded as failed.
func TestLoadRecordsRefreshReport(t *testing.T) {
	ctl := newFileWatchCtrl()

	root := t.TempDir()
	path := filepath.Join(root, "app.properties")
	if err := os.WriteFile(path, []byte("a=1\n"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}

	m, err := ctl.Load(context.Background(), false, path, nil)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	reps := ctl.Reports()
	if len(reps) != 1 {
		t.Fatalf("got %d reports, want 1", len(reps))
	}
	r := reps[0]
	if r.Item != "config" || r.Source != path || r.State != refresh.StateReady ||
		r.Version != refresh.MapVersion(m) {
		t.Fatalf("unexpected report %+v", r)
	}

	missing := filepath.Join(root, "missing.properties")
	if _, err := ctl.Load(context.Background(), false, missing, nil); err == nil {
		t.Fatal("Load missing file should fail")
	}
	reps = ctl.Reports()
	if len(reps) != 2 {
		t.Fatalf("got %d reports, want 2", len(reps))
	}
	for _, rr := range reps {
		if rr.Source == missing && rr.State != refresh.StateFailed {
			t.Fatalf("missing file not recorded as failed: %+v", rr)
		}
	}
}

// TestEventSources pins the watch event -> source attribution: an event naming
// a single source's path attributes it to that source, while a directory-level
// event (an atomic rename or "..data" symlink swap) attributes every source in
// the directory.
func TestEventSources(t *testing.T) {
	c := newWatchCore()
	c.sources["/d"] = map[string]struct{}{"/d/a.yaml": {}, "/d/b.yaml": {}}

	if got := c.eventSources("/d", "/d/a.yaml"); len(got) != 1 || got[0] != "/d/a.yaml" {
		t.Fatalf("got %v, want [/d/a.yaml]", got)
	}
	if got := c.eventSources("/d", "/d/..data"); len(got) != 2 {
		t.Fatalf("got %v, want both sources", got)
	}
}
