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

// This example demonstrates the "file-watch" configuration provider and the
// file-change -> bean hot-reload link, reproducing the exact layout Kubernetes
// uses when it mounts a ConfigMap/Secret as a volume:
//
//		mount/
//		  ..data            -> ..2025_..._NNN   (symlink, atomically swapped on update)
//		  ..2025_..._NNN/   (timestamped data dir holding the real files)
//		  application.properties -> ..data/application.properties  (symlink)
//
//	 1. app.properties imports config from the mount via
//	    spring.config.import=file-watch:./mount/application.properties
//	 2. A connection pool binds the whole pool.* subtree to a single
//	    gs.Dync[PoolConfig] field (see pool.go).
//	 3. The test rewrites the ConfigMap the way the kubelet does — write a new
//	    timestamped data dir, then atomically rename ..data onto it. The provider's
//	    directory watcher sees the rename and triggers a property refresh, and the
//	    pool's bound field updates without a restart.
//
// The pool is the point of the example: it has no refresh logic of its own.
// Connections remember the config they were dialed with and are closed once
// they exceed pool.max-conn-age or their snapshot no longer matches the
// current config, so a hot-reload drains old connections gracefully.
package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"go-spring.org/log"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/smoke"
	_ "go-spring.org/starter-config-file"
	"go-spring.org/stdlib/errutil"
	// Blank-import registers the "file-watch" config provider, consumable via
	// spring.config.import; it reloads when the mounted files change.
)

const mountDir = "./mount"

// Pool is the bean under test. It is registered as a root object so the
// container creates it eagerly and binds its gs.Dync[PoolConfig] field.
func main() {
	// Clean up leftover mount from a prior run so the symlink swap
	// always starts from a known-good state.
	_ = os.RemoveAll(mountDir)

	// Lay down the initial ConfigMap-style mount before the app starts so the
	// import resolves at startup.
	if err := writeConfigMap(initialConfig); err != nil {
		fmt.Fprintln(os.Stderr, "setup mount failed:", err)
		os.Exit(1)
	}

	poolBean := gs.Provide(&Pool{}).As[gs.Rooter]()
	pool := poolBean.Interface().(*Pool)
	// Print on every change so a manual run (-manual) can watch the hot-reload
	// happen; the self-test reads the field directly.
	pool.Cfg.OnChanged(func(newVal, oldVal PoolConfig) {
		fmt.Printf("pool config: %+v -> %+v\n", oldVal, newVal)
	})

	smoke.Main(func() {
		time.Sleep(500 * time.Millisecond)
		runTest(pool)
	}, "Follow the README commands in another terminal.")
}

// initialConfig keeps pool.max-conn-age short so the self-test can observe a
// connection expiring without a long sleep.
const initialConfig = "pool.max-idle=4\npool.max-conn-age=2s\n"

func runTest(p *Pool) {
	ctx := context.Background()
	fail := func(format string, args ...any) {
		log.Error(ctx, log.TagAppDef, errutil.Explain(nil, format, args...), "self-test failed")
		os.Exit(1)
	}

	// 1. The initial mounted config is visible at startup and stamped onto the
	// connection at dial time.
	c1 := p.Get()
	if want := (PoolConfig{MaxIdle: 4, MaxConnAge: 2 * time.Second}); c1.Cfg != want {
		fail("initial config: got %+v want %+v", c1.Cfg, want)
	}
	fmt.Printf("dialed conn #%d with %+v\n", c1.ID, c1.Cfg)
	p.Put(c1)

	// 2. Connection expiry: an idle connection older than pool.max-conn-age is
	// closed on the next Get instead of being handed out.
	time.Sleep(2500 * time.Millisecond)
	c2 := p.Get()
	if c2 == c1 || !c1.closed {
		fail("expired conn #%d should be closed and replaced, got #%d (old closed=%v)", c1.ID, c2.ID, c1.closed)
	}
	fmt.Printf("conn #%d expired after %s, dialed conn #%d\n", c1.ID, 2500*time.Millisecond, c2.ID)
	p.Put(c2)

	// 3. Config hot-reload: rewrite the mount the way Kubernetes does (atomic
	// ..data symlink swap) and wait for the bound gs.Dync field to refresh.
	want := PoolConfig{MaxIdle: 2, MaxConnAge: time.Hour}
	if err := writeConfigMap("pool.max-idle=2\npool.max-conn-age=1h\n"); err != nil {
		log.Error(ctx, log.TagAppDef, err, "update mount failed")
		os.Exit(1)
	}
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		if p.Cfg.Value() == want {
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	if got := p.Cfg.Value(); got != want {
		fail("hot-reload timeout: config=%+v want %+v", got, want)
	}
	fmt.Printf("hot-reload observed: %+v\n", want)

	// 4. The refreshed config applies without any pool-side refresh logic: the
	// connection dialed under the old config is stale by snapshot, so Get
	// closes it and dials a new one that carries the new config.
	c3 := p.Get()
	if c3 == c2 || !c2.closed {
		fail("stale conn #%d should be closed and replaced, got #%d (old closed=%v)", c2.ID, c3.ID, c2.closed)
	}
	if c3.Cfg != want {
		fail("conn #%d should carry new config, got %+v", c3.ID, c3.Cfg)
	}
	fmt.Printf("conn #%d stale by config, dialed conn #%d with %+v\n", c2.ID, c3.ID, c3.Cfg)

	// 5. A fresh connection under the current config is reused, not re-dialed.
	p.Put(c3)
	c4 := p.Get()
	if c4 != c3 {
		fail("conn #%d should be reused, got #%d", c3.ID, c4.ID)
	}
	fmt.Printf("conn #%d reused\n", c3.ID)
	p.Put(c4)
	fmt.Println("pool self-test passed")
}

// writeConfigMap writes application.properties into the mount using the same
// atomic scheme as the kubelet: the payload goes into a fresh timestamped data
// directory, then the ..data symlink is atomically renamed onto it. Key
// symlinks (application.properties -> ..data/application.properties) are created
// once and survive the swap because they point through ..data.
func writeConfigMap(propsContent string) error {
	const key = "application.properties"

	if err := os.MkdirAll(mountDir, 0o755); err != nil {
		return err
	}

	// Fresh timestamped data dir (nanoseconds keep successive writes distinct).
	dataDir := fmt.Sprintf("..%d", time.Now().UnixNano())
	dataPath := filepath.Join(mountDir, dataDir)
	if err := os.MkdirAll(dataPath, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dataPath, key), []byte(propsContent), 0o644); err != nil {
		return err
	}

	// Atomically point ..data at the new data dir via a temp symlink + rename.
	dataLink := filepath.Join(mountDir, "..data")
	tmpLink := filepath.Join(mountDir, "..data_tmp")
	_ = os.Remove(tmpLink)
	if err := os.Symlink(dataDir, tmpLink); err != nil {
		return err
	}
	if err := os.Rename(tmpLink, dataLink); err != nil {
		return err
	}

	// Ensure the key symlink exists (created once; points through ..data).
	keyLink := filepath.Join(mountDir, key)
	if _, err := os.Lstat(keyLink); os.IsNotExist(err) {
		if err := os.Symlink(filepath.Join("..data", key), keyLink); err != nil {
			return err
		}
	}
	return nil
}

// init sets the working directory of the application to the directory
// where this source file resides.
// This ensures that any relative file operations are based on the source file location,
// not the process launch path.
func init() {
	var execDir string
	_, filename, _, ok := runtime.Caller(0)
	if ok {
		execDir = filepath.Dir(filename)
	}
	err := os.Chdir(execDir)
	if err != nil {
		panic(err)
	}
	workDir, err := os.Getwd()
	if err != nil {
		panic(err)
	}
	fmt.Println(workDir)
}
