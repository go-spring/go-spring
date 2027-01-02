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
	"fmt"
	"sync"
	"time"

	"go-spring.org/cloud/lock"
	gredis "go-spring.org/cloud/redis"
	"go-spring.org/cloud/smoke"
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/goutil"

	// Blank-import both starters: starter-redigo publishes the *gredis.Client
	// under spring.redis.<name>, and starter-lock-redis contributes a
	// lock.Locker per spring.lock.<name> that reuses that client by name.
	_ "go-spring.org/starter-lock-redis"
	_ "go-spring.org/starter-redigo"
)

// jobsPrefix and altPrefix mirror spring.lock.jobs.key-prefix and
// spring.lock.alt.key-prefix in app.properties.
const (
	jobsPrefix = "starter-lock-redis:example:"
	altPrefix  = "starter-lock-redis:example-alt:"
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

func main() {
	gs.Provide(&Service{})

	smoke.Run(runTest)
}

// runTest self-asserts the Redis lock contract against a real server. Every
// feature uses keys namespaced by the run timestamp and is deleted at the end,
// so repeated runs against a shared Redis never collide or leak state.
func runTest(ctx context.Context, ts *struct {
	Service *Service `autowire:""`
}) {
	s := ts.Service
	runID := time.Now().UnixNano()

	var keys []string
	track := func(key string) string {
		keys = append(keys, key)
		return key
	}
	keyName := func(tag string) string { return fmt.Sprintf("run-%d-%s", runID, tag) }
	// Key() reports the key the caller passed, not the one stored, so every
	// direct Redis command below adds the locker's key-prefix back itself.
	stored := func(key string) string { return jobsPrefix + key }

	// Feature 1: TryAcquire on a free key succeeds.
	held, ok, err := s.Lock.TryAcquire(ctx, keyName("demo"))
	if err != nil {
		smoke.Fail("Feature 1 (free acquire): %v", err)
	}
	if !(ok && held != nil) {
		smoke.Fail("Feature 1: TryAcquire should have succeeded on a free key")
	}
	track(stored(held.Key()))
	if held.Token() == "" {
		smoke.Fail("Feature 1: acquired lock must carry a fencing token")
	}
	fmt.Println("Feature 1 OK: acquired", held.Key(), "token=", held.Token())

	// Feature 2: A second TryAcquire on the same key must observe contention.
	_, ok2, err := s.Lock.TryAcquire(ctx, keyName("demo"))
	if err != nil {
		smoke.Fail("Feature 2 (contention): %v", err)
	}
	if ok2 {
		smoke.Fail("Feature 2: second TryAcquire should fail while the lock is held")
	}
	fmt.Println("Feature 2 OK: contention observed")

	// Feature 3: Unlock releases the lock, and a subsequent TryAcquire succeeds.
	if err := held.Unlock(ctx); err != nil {
		smoke.Fail("Feature 3 (unlock): %v", err)
	}
	select {
	case <-held.Lost():
	default:
		smoke.Fail("Feature 3: Lost() must close after Unlock")
	}
	held2, ok3, err := s.Lock.TryAcquire(ctx, keyName("demo"))
	if err != nil {
		smoke.Fail("Feature 3 (re-acquire): %v", err)
	}
	if !(ok3 && held2 != nil) {
		smoke.Fail("Feature 3: TryAcquire after Unlock should succeed")
	}
	track(stored(held2.Key()))
	if err := held2.Unlock(ctx); err != nil {
		smoke.Fail("Feature 3 (release re-acquired lock): %v", err)
	}
	fmt.Println("Feature 3 OK: Unlock releases and re-acquire succeeds")

	// Feature 4: Acquire (blocking) with an already-free key returns immediately.
	acquireCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	held3, err := s.Lock.Acquire(acquireCtx, keyName("acq-demo"), lock.WithTTL(5*time.Second))
	if err != nil {
		smoke.Fail("Feature 4 (blocking acquire on free key): %v", err)
	}
	track(stored(held3.Key()))
	if err := held3.Unlock(ctx); err != nil {
		smoke.Fail("Feature 4 (unlock): %v", err)
	}
	fmt.Println("Feature 4 OK: blocking Acquire on a free key returns immediately")

	// Feature 5: Two lockers with different KeyPrefixes do not contend on the
	// same logical key name.
	prefixKey := keyName("prefix")
	hJobs, ok, err := s.Lock.TryAcquire(ctx, prefixKey, lock.WithRenewInterval(-1))
	if err != nil {
		smoke.Fail("Feature 5 (prefix: jobs acquire): %v", err)
	}
	if !ok {
		smoke.Fail("Feature 5: jobs locker should acquire its prefixed key")
	}
	track(stored(hJobs.Key()))
	hAlt, ok, err := s.Alt.TryAcquire(ctx, prefixKey, lock.WithRenewInterval(-1))
	if err != nil {
		smoke.Fail("Feature 5 (prefix: alt acquire): %v", err)
	}
	if !ok {
		smoke.Fail("Feature 5: alt locker must not contend under a different prefix")
	}
	track(altPrefix + hAlt.Key())
	for _, k := range []string{stored(prefixKey), altPrefix + prefixKey} {
		if n, err := s.Redis.Exists(ctx, k).Result(); err != nil || n != 1 {
			smoke.Fail("Feature 5: expected prefixed key %q in redis, exists=%d err=%v", k, n, err)
		}
	}
	if err := hJobs.Unlock(ctx); err != nil {
		smoke.Fail("Feature 5 (jobs unlock): %v", err)
	}
	if err := hAlt.Unlock(ctx); err != nil {
		smoke.Fail("Feature 5 (alt unlock): %v", err)
	}
	fmt.Println("Feature 5 OK: key-prefix separation isolates lockers")

	// Feature 6: Unlock is idempotent — the second call is a no-op, not an error.
	idem, ok, err := s.Lock.TryAcquire(ctx, keyName("idem"), lock.WithRenewInterval(-1))
	if err != nil {
		smoke.Fail("Feature 6 (idempotent unlock: acquire): %v", err)
	}
	if !ok {
		smoke.Fail("Feature 6: acquire should succeed")
	}
	track(stored(idem.Key()))
	if err := idem.Unlock(ctx); err != nil {
		smoke.Fail("Feature 6 (first unlock): %v", err)
	}
	if err := idem.Unlock(ctx); err != nil {
		smoke.Fail("Feature 6: second Unlock must be a no-op: %v", err)
	}
	select {
	case <-idem.Lost():
	default:
		smoke.Fail("Feature 6: Lost() must close after Unlock")
	}
	fmt.Println("Feature 6 OK: Unlock is idempotent")

	// Feature 7: Token fencing after takeover — once the lease expired and a new
	// owner took the key, the stale holder's Unlock reports ErrNotHeld and
	// leaves the new owner's key intact.
	staleKey := keyName("fencing")
	stale, ok, err := s.Lock.TryAcquire(ctx, staleKey,
		lock.WithToken("stale"), lock.WithTTL(30*time.Millisecond), lock.WithRenewInterval(-1))
	if err != nil {
		smoke.Fail("Feature 7 (fencing: stale acquire): %v", err)
	}
	if !ok {
		smoke.Fail("Feature 7: stale holder should acquire")
	}
	track(stored(stale.Key()))
	time.Sleep(80 * time.Millisecond) // let the 30ms lease expire on the server
	fresh, ok, err := s.Lock.TryAcquire(ctx, staleKey,
		lock.WithToken("fresh"), lock.WithRenewInterval(-1))
	if err != nil {
		smoke.Fail("Feature 7 (fencing: fresh acquire): %v", err)
	}
	if !ok {
		smoke.Fail("Feature 7: fresh holder should acquire after expiry")
	}
	track(stored(fresh.Key()))
	err = stale.Unlock(ctx)
	if !errors.Is(err, lock.ErrNotHeld) {
		smoke.Fail("Feature 7: stale Unlock = %v, want ErrNotHeld", err)
	}
	_, ok, err = s.Lock.TryAcquire(ctx, staleKey, lock.WithRenewInterval(-1))
	if err != nil {
		smoke.Fail("Feature 7 (fencing: probe after stale unlock): %v", err)
	}
	if ok {
		smoke.Fail("Feature 7: stale Unlock must not release the new owner's key")
	}
	if err := fresh.Unlock(ctx); err != nil {
		smoke.Fail("Feature 7 (fencing: fresh unlock): %v", err)
	}
	fmt.Println("Feature 7 OK: token fencing protects the new owner")

	// Feature 8: Renew keeps ownership — a renew interval shorter than the TTL
	// keeps the lease alive past several TTLs.
	renewKey := keyName("renew")
	renewed, ok, err := s.Lock.TryAcquire(ctx, renewKey,
		lock.WithTTL(200*time.Millisecond), lock.WithRenewInterval(50*time.Millisecond))
	if err != nil {
		smoke.Fail("Feature 8 (renew: acquire): %v", err)
	}
	if !ok {
		smoke.Fail("Feature 8: acquire should succeed")
	}
	track(stored(renewed.Key()))
	time.Sleep(700 * time.Millisecond) // several TTLs elapse
	_, ok, err = s.Lock.TryAcquire(ctx, renewKey, lock.WithRenewInterval(-1))
	if err != nil {
		smoke.Fail("Feature 8 (renew: contention probe): %v", err)
	}
	if ok {
		smoke.Fail("Feature 8: renew loop should keep the lease alive past the TTL")
	}
	if err := renewed.Unlock(ctx); err != nil {
		smoke.Fail("Feature 8 (renew: unlock): %v", err)
	}
	fmt.Println("Feature 8 OK: renew keeps ownership past the TTL")

	// Feature 9: Lost fires when the key vanishes — an external takeover (here a
	// direct DEL) closes the holder's Lost channel.
	lostKey := keyName("lost")
	lostHeld, ok, err := s.Lock.TryAcquire(ctx, lostKey,
		lock.WithTTL(30*time.Second), lock.WithRenewInterval(20*time.Millisecond))
	if err != nil {
		smoke.Fail("Feature 9 (lost: acquire): %v", err)
	}
	if !ok {
		smoke.Fail("Feature 9: acquire should succeed")
	}
	track(stored(lostHeld.Key()))
	_, err = s.Redis.NewCommand("DEL", stored(lostHeld.Key())).Result(ctx)
	if err != nil {
		smoke.Fail("Feature 9 (lost: external DEL): %v", err)
	}
	select {
	case <-lostHeld.Lost():
	case <-time.After(2 * time.Second):
		smoke.Fail("Feature 9: Lost() did not close after the key vanished")
	}
	fmt.Println("Feature 9 OK: Lost fires when the key vanishes")

	// Feature 10: Acquire blocks while the lock is held and proceeds once the
	// holder releases it.
	blockKey := keyName("block")
	blockHeld, ok, err := s.Lock.TryAcquire(ctx, blockKey, lock.WithRenewInterval(-1))
	if err != nil {
		smoke.Fail("Feature 10 (blocking: acquire): %v", err)
	}
	if !ok {
		smoke.Fail("Feature 10: acquire should succeed")
	}
	track(stored(blockHeld.Key()))

	acquired := make(chan lock.Lock, 1)
	goutil.Go(ctx, func(ctx context.Context) {
		lk, err := s.Lock.Acquire(ctx, blockKey,
			lock.WithRetryInterval(10*time.Millisecond), lock.WithRenewInterval(-1))
		if err != nil {
			acquired <- nil
			return
		}
		acquired <- lk
	}, goutil.InheritCancel)

	select {
	case <-acquired:
		smoke.Fail("Feature 10: Acquire returned while the lock was still held")
	case <-time.After(40 * time.Millisecond):
	}
	if err := blockHeld.Unlock(ctx); err != nil {
		smoke.Fail("Feature 10 (blocking: release): %v", err)
	}
	select {
	case lk := <-acquired:
		if lk == nil {
			smoke.Fail("Feature 10: blocked Acquire returned an error")
		}
		track(stored(lk.Key()))
		if err := lk.Unlock(ctx); err != nil {
			smoke.Fail("Feature 10 (blocking: unlock waiter): %v", err)
		}
	case <-time.After(2 * time.Second):
		smoke.Fail("Feature 10: Acquire did not proceed after release")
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
		goutil.Go(ctx, func(ctx context.Context) {
			defer wg.Done()
			lk, ok, err := s.Lock.TryAcquire(ctx, raceKey,
				lock.WithToken(fmt.Sprintf("t%d", i)), lock.WithRenewInterval(-1))
			mu.Lock()
			defer mu.Unlock()
			if err == nil && ok {
				winners++
				winner = lk
			}
		}, goutil.InheritCancel)
	}
	wg.Wait()
	if winners != 1 {
		smoke.Fail("Feature 11: %d winners, want exactly 1", winners)
	}
	track(stored(winner.Key()))
	if err := winner.Unlock(ctx); err != nil {
		smoke.Fail("Feature 11 (winner unlock): %v", err)
	}
	fmt.Println("Feature 11 OK: concurrent TryAcquire has exactly one winner")

	// Clean up every key this run touched.
	if len(keys) > 0 {
		args := make([]any, len(keys))
		for i, k := range keys {
			args[i] = k
		}
		_, err := s.Redis.NewCommand("DEL", args...).Result(ctx)
		if err != nil {
			smoke.Fail("cleanup DEL: %v", err)
		}
	}

	fmt.Println("starter-lock-redis smoke test passed")
	verifyObservability()
}
