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

package main

import (
	"context"
	"fmt"
	"os"
	"sync"

	"github.com/casbin/casbin/v2/persist"
	fileadapter "github.com/casbin/casbin/v2/persist/file-adapter"
	"go-spring.org/cloud/smoke"
	"go-spring.org/spring/gs"
	StarterCasbin "go-spring.org/starter-casbin"
)

// Service consumes the Casbin enforcer purely by injection. The bean is named
// after its config group key (${spring.casbin.rbac.*} -> "rbac"), so we bind it
// with `autowire:"rbac"`. The bean type is the starter's *Enforcer wrapper,
// which embeds *casbin.Enforcer, so Enforce and friends are used directly.
type Service struct {
	Enforcer *StarterCasbin.Enforcer `autowire:"rbac"`
}

// Allowed answers whether subject sub may perform act on obj.
func (s *Service) Allowed(sub, obj, act string) bool {
	ok, err := s.Enforcer.Enforce(sub, obj, act)
	if err != nil {
		smoke.Fail("enforce failed: %v", err)
	}
	return ok
}

// policyPath is a runtime-owned copy of the policy, used to prove hot reload
// without mutating the checked-in fixture.
var policyPath string

// watcher is the demo persist.Watcher registered under "local". A production
// deployment would register a distributed watcher (Redis, etcd, ...) whose
// remote updates fire the callback; here we invoke it directly to prove the
// enforcer reloads its policy on signal.
var watcher = &localWatcher{}

// localWatcher is a minimal persist.Watcher: it records the enforcer's reload
// callback and lets the example trigger it via Update, standing in for a
// cross-instance change notification.
type localWatcher struct {
	mu sync.Mutex
	cb func(string)
}

func (w *localWatcher) SetUpdateCallback(cb func(string)) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.cb = cb
	return nil
}

func (w *localWatcher) Update() error {
	w.mu.Lock()
	cb := w.cb
	w.mu.Unlock()
	if cb != nil {
		cb("")
	}
	return nil
}

func (w *localWatcher) Close() {}

func init() {
	// Seed a writable policy file from the checked-in fixture, then contribute
	// the adapter + watcher the config names ("file"/"local") as ordinary beans.
	// The starter's Module injects them by name, so there is no global registry.
	// Registration lives in init (not main) so it is part of the package wiring
	// rather than a runtime side effect.
	seedPolicy()
	gs.Provide(func() persist.Adapter { return fileadapter.NewAdapter(policyPath) }).
		Name("file").As[persist.Adapter]()
	gs.Provide(func() persist.Watcher { return watcher }).
		Name("local").As[persist.Watcher]()

}

func main() {
	gs.Provide(&Service{}).As[gs.Rooter]()

	smoke.Run(runTest, "casbin runs in-process; there is no HTTP server to call")
}

func runTest(ctx context.Context, ts *struct {
	Service *Service `autowire:""`
}) {
	s := ts.Service
	// Policies loaded through the registered file adapter.
	// alice is admin -> read+write allowed.
	if !s.Allowed("alice", "/data", "read") {
		smoke.Fail("expected alice read allowed")
	}
	if !s.Allowed("alice", "/data", "write") {
		smoke.Fail("expected alice write allowed")
	}
	// bob is viewer -> read only.
	if !s.Allowed("bob", "/data", "read") {
		smoke.Fail("expected bob read allowed")
	}
	if s.Allowed("bob", "/data", "write") {
		smoke.Fail("expected bob write denied")
	}
	// carol is unknown -> denied for now.
	if s.Allowed("carol", "/data", "read") {
		smoke.Fail("expected carol read denied")
	}

	// Hot reload: grant carol the admin role in the backing store, then signal
	// the watcher. The enforcer's callback reloads the policy, so carol is now
	// allowed — without restarting the app.
	appendPolicy("g, carol, admin")
	if err := watcher.Update(); err != nil {
		smoke.Fail("watcher update failed: %v", err)
	}
	if !s.Allowed("carol", "/data", "read") {
		smoke.Fail("expected carol read allowed after hot reload")
	}
}

// seedPolicy copies the checked-in policy into a temp file the example can
// mutate at runtime, leaving the fixture untouched.
func seedPolicy() {
	src, err := os.ReadFile("./conf/policy.csv")
	if err != nil {
		panic(err)
	}
	f, err := os.CreateTemp("", "casbin-policy-*.csv")
	if err != nil {
		panic(err)
	}
	if _, err := f.Write(src); err != nil {
		panic(err)
	}
	_ = f.Close()
	policyPath = f.Name()
}

// appendPolicy adds a policy line to the backing store used by the adapter.
func appendPolicy(line string) {
	f, err := os.OpenFile(policyPath, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		smoke.Fail("append policy failed: %v", err)
	}
	defer func() { _ = f.Close() }()
	if _, err := fmt.Fprintln(f, line); err != nil {
		smoke.Fail("append policy failed: %v", err)
	}
}
