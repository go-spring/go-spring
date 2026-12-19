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
	"path/filepath"
	"runtime"
	"time"

	"go-spring.org/cloud/lock"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/smoke"
	_ "go-spring.org/starter-lock-etcd"
	// Blank-import the etcd backend. Switching to Redis/Consul is a one-line
	// change here plus a properties swap under spring.lock.
)

// Service consumes the framework-agnostic lock.Locker interface. The concrete
// implementation is chosen by which starter is blank-imported.
type Service struct {
	Locker lock.Locker `autowire:"main"`
}

func main() {
	svrBean := gs.Provide(&Service{}).As[gs.Rooter]()

	smoke.Main(func() {
		time.Sleep(500 * time.Millisecond)
		runTest(svrBean.Interface().(*Service))
	}, "Follow the README commands in another terminal.")
}

func runTest(s *Service) {
	ctx := context.Background()
	key := "example/resource"

	// Feature 1: TryAcquire succeeds when no one holds the key.
	first, ok, err := s.Locker.TryAcquire(ctx, key, lock.WithTTL(10*time.Second))
	if err != nil {
		smoke.Fail("first TryAcquire error: %v", err)
	}
	if !ok || first == nil {
		smoke.Fail("first TryAcquire should have succeeded")
	}
	if first.Key() != key {
		smoke.Fail("first.Key() mismatch: %q", first.Key())
	}
	if first.Token() == "" {
		smoke.Fail("first.Token() must be non-empty")
	}

	// Feature 2: mutual exclusion — a second TryAcquire on the same key
	// reports contention (ok=false, err=nil, lock=nil).
	if second, ok2, err2 := s.Locker.TryAcquire(ctx, key); err2 != nil {
		smoke.Fail("second TryAcquire error: %v", err2)
	} else if ok2 || second != nil {
		smoke.Fail("second TryAcquire should have been contended")
	}

	// Feature 3: Lost stays open while the lock is held.
	select {
	case <-first.Lost():
		smoke.Fail("Lost() fired before Unlock")
	default:
	}

	// Feature 4: idempotent Unlock — closes Lost() and returns nil on repeat.
	if err := first.Unlock(ctx); err != nil {
		smoke.Fail("Unlock error: %v", err)
	}
	select {
	case <-first.Lost():
	case <-time.After(2 * time.Second):
		smoke.Fail("Lost() did not close after Unlock")
	}
	if err := first.Unlock(ctx); err != nil {
		smoke.Fail("second Unlock should be idempotent, got: %v", err)
	}

	// Feature 5: the key is now free — a fresh acquisition succeeds.
	next, ok3, err := s.Locker.TryAcquire(ctx, key)
	if err != nil {
		smoke.Fail("re-acquire error: %v", err)
	}
	if !ok3 || next == nil {
		smoke.Fail("re-acquire should have succeeded after Unlock")
	}
	_ = next.Unlock(ctx)

	fmt.Println("Response from server: all etcd lock features OK")
	verifyObservability()
}

// ----------------------------------------------------------------------------
// Change working directory
// ----------------------------------------------------------------------------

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
