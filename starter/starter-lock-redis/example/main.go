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
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"syscall"
	"time"

	"go-spring.org/cloud/lock"
	gredis "go-spring.org/cloud/redis"
	"go-spring.org/log"
	"go-spring.org/spring/gs"

	// Blank-import both starters: starter-redigo publishes the *gredis.Client
	// under spring.redis.<name>, and starter-lock-redis contributes a
	// lock.Locker per spring.lock.<name> that reuses that client by name.
	_ "go-spring.org/starter-lock-redis"
	_ "go-spring.org/starter-redigo"
)

// Service exercises the injected lockers. The `jobs` and `alt` tags match the
// instance names in app.properties; both reuse the "cache" redis client but
// carry different key prefixes. Redis is the borrowed client used to observe
// and clean up keys directly.
type Service struct {
	Lock  lock.Locker    `autowire:"jobs"`
	Alt   lock.Locker    `autowire:"alt"`
	Redis *gredis.Client `autowire:"cache"`
}

var manual = flag.Bool("manual", false, "run in manual verification mode (server stays up)")

func main() {
	flag.Parse()
	// Unset env vars that leak from the developer shell so runs are reproducible
	// and consistent with sibling examples.
	_ = os.Unsetenv("_")
	_ = os.Unsetenv("TERM")
	_ = os.Unsetenv("TERM_SESSION_ID")
	svrBean := gs.Provide(&Service{}).Export(gs.As[gs.Rooter]())

	if !*manual {
		go func() {
			time.Sleep(500 * time.Millisecond)
			runTest(svrBean.Interface().(*Service))
		}()
	} else {

		fmt.Println("=== Manual verification mode ===")
		fmt.Println("Server is running. Follow the README commands in another terminal.")
		fmt.Println("Press Ctrl+C to stop.")
	}
	gs.Run()
}

// runTest self-asserts the Redis lock contract against a real server. Every
// feature uses keys namespaced by the run timestamp and is deleted at the end,
// so repeated runs against a shared Redis never collide or leak state.
func runTest(s *Service) {
	ctx := context.Background()
	runID := time.Now().UnixNano()

	var keys []string
	track := func(key string) string {
		keys = append(keys, key)
		return key
	}
	keyName := func(tag string) string { return fmt.Sprintf("run-%d-%s", runID, tag) }

	// Feature 1: TryAcquire on a free key succeeds.
	held, ok, err := s.Lock.TryAcquire(ctx, keyName("demo"))
	requireNoErr(err, "Feature 1 (free acquire)")
	require(ok && held != nil, "Feature 1: TryAcquire should have succeeded on a free key")
	track(held.Key())
	require(held.Token() != "", "Feature 1: acquired lock must carry a fencing token")
	fmt.Println("Feature 1 OK: acquired", held.Key(), "token=", held.Token())

	// Feature 2: A second TryAcquire on the same key must observe contention.
	_, ok2, err := s.Lock.TryAcquire(ctx, keyName("demo"))
	requireNoErr(err, "Feature 2 (contention)")
	require(!ok2, "Feature 2: second TryAcquire should fail while the lock is held")
	fmt.Println("Feature 2 OK: contention observed")

	// Feature 3: Unlock releases the lock, and a subsequent TryAcquire succeeds.
	requireNoErr(held.Unlock(ctx), "Feature 3 (unlock)")
	select {
	case <-held.Lost():
	default:
		failf("Feature 3: Lost() must close after Unlock")
	}
	held2, ok3, err := s.Lock.TryAcquire(ctx, keyName("demo"))
	requireNoErr(err, "Feature 3 (re-acquire)")
	require(ok3 && held2 != nil, "Feature 3: TryAcquire after Unlock should succeed")
	track(held2.Key())
	requireNoErr(held2.Unlock(ctx), "Feature 3 (release re-acquired lock)")
	fmt.Println("Feature 3 OK: Unlock releases and re-acquire succeeds")

	// Feature 4: Acquire (blocking) with an already-free key returns immediately.
	acquireCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	held3, err := s.Lock.Acquire(acquireCtx, keyName("acq-demo"), lock.WithTTL(5*time.Second))
	requireNoErr(err, "Feature 4 (blocking acquire on free key)")
	track(held3.Key())
	requireNoErr(held3.Unlock(ctx), "Feature 4 (unlock)")
	fmt.Println("Feature 4 OK: blocking Acquire on a free key returns immediately")

	// Feature 5: Two lockers with different KeyPrefixes do not contend on the
	// same logical key name.
	prefixKey := keyName("prefix")
	hJobs, ok, err := s.Lock.TryAcquire(ctx, prefixKey, lock.WithRenewInterval(-1))
	requireNoErr(err, "Feature 5 (prefix: jobs acquire)")
	require(ok, "Feature 5: jobs locker should acquire its prefixed key")
	track(hJobs.Key())
	hAlt, ok, err := s.Alt.TryAcquire(ctx, prefixKey, lock.WithRenewInterval(-1))
	requireNoErr(err, "Feature 5 (prefix: alt acquire)")
	require(ok, "Feature 5: alt locker must not contend under a different prefix")
	track(hAlt.Key())
	require(hJobs.Key() != hAlt.Key(), "Feature 5: prefixes must produce distinct Redis keys")
	requireNoErr(hJobs.Unlock(ctx), "Feature 5 (jobs unlock)")
	requireNoErr(hAlt.Unlock(ctx), "Feature 5 (alt unlock)")
	fmt.Println("Feature 5 OK: key-prefix separation isolates lockers")

	// Feature 6: Unlock is idempotent — the second call is a no-op, not an error.
	idem, ok, err := s.Lock.TryAcquire(ctx, keyName("idem"), lock.WithRenewInterval(-1))
	requireNoErr(err, "Feature 6 (idempotent unlock: acquire)")
	require(ok, "Feature 6: acquire should succeed")
	track(idem.Key())
	requireNoErr(idem.Unlock(ctx), "Feature 6 (first unlock)")
	requireNoErr(idem.Unlock(ctx), "Feature 6: second Unlock must be a no-op")
	select {
	case <-idem.Lost():
	default:
		failf("Feature 6: Lost() must close after Unlock")
	}
	fmt.Println("Feature 6 OK: Unlock is idempotent")

	// Feature 7: Token fencing after takeover — once the lease expired and a new
	// owner took the key, the stale holder's Unlock reports ErrNotHeld and
	// leaves the new owner's key intact.
	staleKey := keyName("fencing")
	stale, ok, err := s.Lock.TryAcquire(ctx, staleKey,
		lock.WithToken("stale"), lock.WithTTL(30*time.Millisecond), lock.WithRenewInterval(-1))
	requireNoErr(err, "Feature 7 (fencing: stale acquire)")
	require(ok, "Feature 7: stale holder should acquire")
	track(stale.Key())
	time.Sleep(80 * time.Millisecond) // let the 30ms lease expire on the server
	fresh, ok, err := s.Lock.TryAcquire(ctx, staleKey,
		lock.WithToken("fresh"), lock.WithRenewInterval(-1))
	requireNoErr(err, "Feature 7 (fencing: fresh acquire)")
	require(ok, "Feature 7: fresh holder should acquire after expiry")
	track(fresh.Key())
	err = stale.Unlock(ctx)
	require(errors.Is(err, lock.ErrNotHeld), "Feature 7: stale Unlock = %v, want ErrNotHeld", err)
	_, ok, err = s.Lock.TryAcquire(ctx, staleKey, lock.WithRenewInterval(-1))
	requireNoErr(err, "Feature 7 (fencing: probe after stale unlock)")
	require(!ok, "Feature 7: stale Unlock must not release the new owner's key")
	requireNoErr(fresh.Unlock(ctx), "Feature 7 (fencing: fresh unlock)")
	fmt.Println("Feature 7 OK: token fencing protects the new owner")

	// Feature 8: Renew keeps ownership — a renew interval shorter than the TTL
	// keeps the lease alive past several TTLs.
	renewKey := keyName("renew")
	renewed, ok, err := s.Lock.TryAcquire(ctx, renewKey,
		lock.WithTTL(200*time.Millisecond), lock.WithRenewInterval(50*time.Millisecond))
	requireNoErr(err, "Feature 8 (renew: acquire)")
	require(ok, "Feature 8: acquire should succeed")
	track(renewed.Key())
	time.Sleep(700 * time.Millisecond) // several TTLs elapse
	_, ok, err = s.Lock.TryAcquire(ctx, renewKey, lock.WithRenewInterval(-1))
	requireNoErr(err, "Feature 8 (renew: contention probe)")
	require(!ok, "Feature 8: renew loop should keep the lease alive past the TTL")
	requireNoErr(renewed.Unlock(ctx), "Feature 8 (renew: unlock)")
	fmt.Println("Feature 8 OK: renew keeps ownership past the TTL")

	// Feature 9: Lost fires when the key vanishes — an external takeover (here a
	// direct DEL) closes the holder's Lost channel.
	lostKey := keyName("lost")
	lostHeld, ok, err := s.Lock.TryAcquire(ctx, lostKey,
		lock.WithTTL(30*time.Second), lock.WithRenewInterval(20*time.Millisecond))
	requireNoErr(err, "Feature 9 (lost: acquire)")
	require(ok, "Feature 9: acquire should succeed")
	track(lostHeld.Key())
	_, err = s.Redis.NewCommand("DEL", lostHeld.Key()).Result(ctx)
	requireNoErr(err, "Feature 9 (lost: external DEL)")
	select {
	case <-lostHeld.Lost():
	case <-time.After(2 * time.Second):
		failf("Feature 9: Lost() did not close after the key vanished")
	}
	fmt.Println("Feature 9 OK: Lost fires when the key vanishes")

	// Feature 10: Acquire blocks while the lock is held and proceeds once the
	// holder releases it.
	blockKey := keyName("block")
	blockHeld, ok, err := s.Lock.TryAcquire(ctx, blockKey, lock.WithRenewInterval(-1))
	requireNoErr(err, "Feature 10 (blocking: acquire)")
	require(ok, "Feature 10: acquire should succeed")
	track(blockHeld.Key())

	acquired := make(chan lock.Lock, 1)
	go func() {
		lk, err := s.Lock.Acquire(ctx, blockKey,
			lock.WithRetryInterval(10*time.Millisecond), lock.WithRenewInterval(-1))
		if err != nil {
			acquired <- nil
			return
		}
		acquired <- lk
	}()

	select {
	case <-acquired:
		failf("Feature 10: Acquire returned while the lock was still held")
	case <-time.After(40 * time.Millisecond):
	}
	requireNoErr(blockHeld.Unlock(ctx), "Feature 10 (blocking: release)")
	select {
	case lk := <-acquired:
		require(lk != nil, "Feature 10: blocked Acquire returned an error")
		track(lk.Key())
		requireNoErr(lk.Unlock(ctx), "Feature 10 (blocking: unlock waiter)")
	case <-time.After(2 * time.Second):
		failf("Feature 10: Acquire did not proceed after release")
	}
	fmt.Println("Feature 10 OK: Acquire blocks until released")

	// Feature 11: Concurrent TryAcquire has exactly one winner.
	raceKey := keyName("race")
	const n = 16
	var wg sync.WaitGroup
	var mu sync.Mutex
	winners := 0
	var winner lock.Lock
	for i := range n {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			lk, ok, err := s.Lock.TryAcquire(ctx, raceKey,
				lock.WithToken(fmt.Sprintf("t%d", i)), lock.WithRenewInterval(-1))
			mu.Lock()
			defer mu.Unlock()
			if err == nil && ok {
				winners++
				winner = lk
			}
		}(i)
	}
	wg.Wait()
	require(winners == 1, "Feature 11: %d winners, want exactly 1", winners)
	track(winner.Key())
	requireNoErr(winner.Unlock(ctx), "Feature 11 (winner unlock)")
	fmt.Println("Feature 11 OK: concurrent TryAcquire has exactly one winner")

	// Clean up every key this run touched.
	if len(keys) > 0 {
		args := make([]any, len(keys))
		for i, k := range keys {
			args[i] = k
		}
		_, err := s.Redis.NewCommand("DEL", args...).Result(ctx)
		requireNoErr(err, "cleanup DEL")
	}

	fmt.Println("starter-lock-redis smoke test passed")
	_ = syscall.Kill(os.Getpid(), syscall.SIGTERM)
}

func failf(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	log.Error(context.Background(), log.TagAppDef, errors.New(msg), msg)
	os.Exit(1)
}

func requireNoErr(err error, what string) {
	if err != nil {
		failf("%s: %v", what, err)
	}
}

func require(cond bool, format string, args ...any) {
	if !cond {
		failf(format, args...)
	}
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
