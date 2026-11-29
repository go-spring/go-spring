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
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"time"

	"go-spring.org/cloud/experimental/session"
	gredis "go-spring.org/cloud/redis"
	"go-spring.org/log"
	"go-spring.org/spring/gs"

	// Blank-import both starters: starter-redigo publishes the *redis.Client
	// under spring.redis.<name>, and starter-session-redis contributes a
	// session.SessionStore per spring.session.redis.<name> that reuses that
	// client by name.
	_ "go-spring.org/starter-redigo"
	_ "go-spring.org/starter-session-redis"
)

// idleTimeout is deliberately short so the smoke test can prove expiry without a
// long wait. Every request that carries a session slides this deadline forward.
const idleTimeout = 2 * time.Second

var manual = flag.Bool("manual", false, "run in manual verification mode (server stays up)")

// runPrefix gives every run its own Redis key space, so a shared server never
// leaks state between runs. The web and alt stores get disjoint prefixes over
// the same client to prove that key-prefix isolation is real.
var runPrefix = fmt.Sprintf("starter-session-redis:example:%d:", time.Now().UnixNano())

// Captured when the beans are constructed so runTest can assert against the
// same store and client the HTTP handlers use.
var (
	webStore    session.SessionStore
	altStore    session.SessionStore
	redisClient *gredis.Client
)

func main() {
	flag.Parse()
	// Unset env vars that leak from the developer shell so runs are reproducible
	// and consistent with sibling examples.
	_ = os.Unsetenv("_")
	_ = os.Unsetenv("TERM")
	_ = os.Unsetenv("TERM_SESSION_ID")
	// Command-line properties outrank the bundled app.properties, so override
	// both prefixes with this run's timestamps. -D is go-spring's highest
	// priority config layer.
	os.Args = append(os.Args,
		"-D", "spring.session.redis.web.key-prefix="+runPrefix+"web:",
		"-D", "spring.session.redis.alt.key-prefix="+runPrefix+"alt:",
	)
	// mgrA and mgrB share ONE Redis-backed store. They model two replicas: no
	// in-process state is shared between them, only Redis. What A writes, B reads.
	gs.Provide(func(store session.SessionStore, alt session.SessionStore, client *gredis.Client) (*gs.HttpServeMux, error) {
		webStore, altStore, redisClient = store, alt, client
		opt := session.Options{IdleTimeout: idleTimeout}
		mgrA, err := session.NewManager(store, opt, nil)
		if err != nil {
			return nil, err
		}
		mgrB, err := session.NewManager(store, opt, nil)
		if err != nil {
			return nil, err
		}

		mux := http.NewServeMux()

		// Replica A: writes an attribute.
		mux.Handle("/a/set", mgrA.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			s, _ := session.FromContext(r.Context())
			session.Set(s, "user", r.URL.Query().Get("user"))
			_, _ = w.Write([]byte("ok"))
		})))

		// Replica A: rotates the session id (session-fixation defense on login)
		// while keeping the attributes.
		mux.Handle("/a/login", mgrA.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			s, _ := session.FromContext(r.Context())
			s.RenewID()
			_, _ = w.Write([]byte("ok"))
		})))

		// Replica B: reads the attribute A wrote — only possible via the shared store.
		mux.Handle("/b/get", mgrB.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			s, _ := session.FromContext(r.Context())
			if v, ok, _ := session.Get[string](s, "user"); ok {
				_, _ = w.Write([]byte(v))
			}
		})))

		return &gs.HttpServeMux{Handler: mux}, nil
	}, gs.IndexArg(0, gs.TagArg("redis.web")), gs.IndexArg(1, gs.TagArg("redis.alt")), gs.IndexArg(2, gs.TagArg("cache")))

	if !*manual {
		go func() {
			time.Sleep(500 * time.Millisecond)
			runTest()
		}()
	} else {

		fmt.Println("=== Manual verification mode ===")
		fmt.Println("Server is running. Follow the README commands in another terminal.")
		fmt.Println("Press Ctrl+C to stop.")
	}
	gs.Run()
}

const base = "http://127.0.0.1:9090"

func runTest() {
	ctx := context.Background()
	if webStore == nil || altStore == nil || redisClient == nil {
		fail("session store/client beans were not wired")
	}

	// Feature 1: cross-replica sharing. A writes user=alice and hands back a
	// cookie; B, sharing only Redis, reads it back.
	cookie := doExpect("/a/set?user=alice", "", "ok")
	if cookie == "" {
		fail("no session cookie issued by /a/set")
	}
	fmt.Println("A wrote session, cookie=", cookie)

	if body := getWith("/b/get", cookie); body != "alice" {
		fail("cross-replica read: expected \"alice\", got %q", body)
	}
	fmt.Println("B read \"alice\" from the shared store: OK")

	// Feature 2: the stored key is <key-prefix><id> and its TTL is the idle
	// timeout. A second store with a different prefix over the same id sees
	// nothing, so applications can share one Redis without collisions.
	webKey := runPrefix + "web:" + cookie
	if n, err := redisClient.Exists(ctx, webKey).Result(); err != nil || n != 1 {
		fail("expected prefixed key %q in redis, exists=%d err=%v", webKey, n, err)
	}
	if n, err := redisClient.Exists(ctx, cookie).Result(); err != nil || n != 0 {
		fail("unprefixed key %q should not exist, exists=%d err=%v", cookie, n, err)
	}
	ttlMillis, err := redisClient.PTTL(ctx, webKey).Result()
	if err != nil || ttlMillis <= 0 || ttlMillis > (idleTimeout+time.Second).Milliseconds() {
		fail("session TTL = %dms err=%v; want (0, %v]", ttlMillis, err, idleTimeout+time.Second)
	}
	if s, found, err := altStore.Load(ctx, cookie); err != nil || found || s != nil {
		fail("a store with another key prefix must not see the session: s=%v found=%v err=%v", s, found, err)
	}
	if _, found, err := webStore.Load(ctx, cookie); err != nil || !found {
		fail("primary store should load the session: found=%v err=%v", found, err)
	}
	fmt.Println("Key layout, Redis TTL and key-prefix isolation: OK")

	// Feature 3: session-fixation defense. Login rotates the id; the new cookie
	// differs, the attributes survive, and the OLD id is gone from the store.
	newCookie := doExpect("/a/login", cookie, "ok")
	if newCookie == "" || newCookie == cookie {
		fail("login did not rotate the session id (old=%q new=%q)", cookie, newCookie)
	}
	if body := getWith("/b/get", newCookie); body != "alice" {
		fail("after renew: expected \"alice\", got %q", body)
	}
	if body := getWith("/b/get", cookie); body != "" {
		fail("old session id should be dead after renew, got %q", body)
	}
	if n, err := redisClient.Exists(ctx, webKey).Result(); err != nil || n != 0 {
		fail("old prefixed key should be deleted, exists=%d err=%v", n, err)
	}
	fmt.Println("Session id rotated on login, old id destroyed: OK")

	// Feature 4: idle expiry. Let the session sit idle past the timeout, then a
	// read finds nothing.
	time.Sleep(idleTimeout + time.Second)
	if body := getWith("/b/get", newCookie); body != "" {
		fail("session should have expired after idle timeout, got %q", body)
	}
	fmt.Println("Session expired after idle timeout: OK")

	// Feature 5: store miss and idempotent delete. Loading an unknown id reports
	// found=false with no error; deleting an absent key is not an error either.
	missing := fmt.Sprintf("missing-%d", time.Now().UnixNano())
	if s, found, err := webStore.Load(ctx, missing); err != nil || found || s != nil {
		fail("load unknown id: s=%v found=%v err=%v", s, found, err)
	}
	for _, id := range []string{missing, newCookie} {
		if err := webStore.Delete(ctx, id); err != nil {
			fail("delete %q: %v", id, err)
		}
	}
	if n, err := redisClient.Exists(ctx, runPrefix+"web:"+newCookie).Result(); err != nil || n != 0 {
		fail("expired session key should be gone, exists=%d err=%v", n, err)
	}
	fmt.Println("Store miss and idempotent delete: OK")

	// Leave the shared Redis clean even if an assertion failed mid-way.
	if keys, err := redisClient.Keys(ctx, runPrefix+"*").Result(); err == nil && len(keys) > 0 {
		_, _ = redisClient.Del(ctx, keys...).Result()
	}

	fmt.Println("starter-session-redis smoke test passed")
	_ = syscall.Kill(os.Getpid(), syscall.SIGTERM)
}

// doExpect sends GET path (optionally carrying cookie), asserts the body equals
// want, and returns the session cookie value from the response (or "" if none).
func doExpect(path, cookie, want string) string {
	body, setCookie := get(path, cookie)
	if body != want {
		fail("%s: expected body %q, got %q", path, want, body)
	}
	return setCookie
}

// getWith sends GET path carrying cookie and returns the body.
func getWith(path, cookie string) string {
	body, _ := get(path, cookie)
	return body
}

// get performs one GET, returning the response body and the SESSION cookie value
// set by the response (empty when none or when it was cleared).
func get(path, cookie string) (body, sessionCookie string) {
	req, err := http.NewRequest(http.MethodGet, base+path, nil)
	if err != nil {
		fail("build request %s: %v", path, err)
	}
	if cookie != "" {
		req.AddCookie(&http.Cookie{Name: "SESSION", Value: cookie})
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		fail("GET %s: %v", path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(resp.Body)
	for _, c := range resp.Cookies() {
		if c.Name == "SESSION" && c.MaxAge >= 0 {
			sessionCookie = c.Value
		}
	}
	return string(b), sessionCookie
}

func fail(format string, args ...any) {
	log.Record(context.Background(), log.ErrorLevel, log.TagAppDef, 2, log.Msgf(format, args...))
	os.Exit(1)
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
