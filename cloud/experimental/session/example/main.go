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

// Command example demonstrates cloud/experimental/session in a Go-Spring
// application over the bundled in-process Memory store: mounting the Manager
// middleware, lazy session allocation, typed attribute access, session-id
// rotation on login, logout invalidation, and idle expiry.
//
// The store arrives as a bean: starter-session-memory turns each
// spring.session.<name>.backend=memory config entry into a session.SessionStore.
// A distributed backend is the same bean type from starter-session-redis, and
// switching is a one-value change (backend=redis plus its keys); nothing in
// this file changes.
//
// It self-asserts every step and exits non-zero on mismatch, so it doubles as
// the package's smoke test. No external services are required.
package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"go-spring.org/cloud/experimental/session"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	StarterHTTPServer "go-spring.org/starter-http-server"
	_ "go-spring.org/starter-session-memory"
)

// user is an attribute value read back through the typed session.Get.
type user struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// idleTimeout is deliberately short so the example can prove idle expiry
// without a long wait. Every request that carries a session slides this
// deadline forward.
const idleTimeout = 2 * time.Second

func init() {
	// One Manager, one store: the middleware is the single seam where session
	// transport lives; handlers only ever see the request context. The http
	// entry's Driver mounts all four routes on the server starter-http-server
	// builds from ${spring.http.api}.
	gs.Provide(func(store session.SessionStore) StarterHTTPServer.Driver { return &apiDriver{store: store} }).Name("api")
}

// apiDriver is the application's Driver for the http entry.
type apiDriver struct {
	store session.SessionStore
}

func (d *apiDriver) CreateServer(ctx context.Context, name string, c StarterHTTPServer.Config) (*StarterHTTPServer.Server, error) {
	s, err := StarterHTTPServer.DefaultDriver{}.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	mgr, err := session.NewManager(d.store, session.Options{IdleTimeout: idleTimeout}, nil)
	if err != nil {
		return nil, err
	}
	mux := s.ServeMux()
	mux.Handle("/public", mgr.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// This handler never touches the session: no store entry, no cookie.
		_, _ = w.Write([]byte("public"))
	})))
	mux.Handle("/login", mgr.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s, _ := session.FromContext(r.Context())
		// Rotate the id the client presented pre-authentication (session-fixation
		// defense), then record who logged in.
		s.RenewID()
		session.Set(s, "user", user{ID: 7, Name: r.URL.Query().Get("name")})
		_, _ = w.Write([]byte("ok"))
	})))
	mux.Handle("/profile", mgr.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s, _ := session.FromContext(r.Context())
		u, ok, err := session.Get[user](s, "user")
		if err != nil || !ok {
			_, _ = w.Write([]byte("anonymous"))
			return
		}
		_, _ = fmt.Fprintf(w, "%s", u.Name)
	})))
	mux.Handle("/logout", mgr.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s, _ := session.FromContext(r.Context())
		s.Invalidate()
		_, _ = w.Write([]byte("bye"))
	})))
	return s, nil
}

func main() {
	gs.RunSmoke(func() {
		time.Sleep(500 * time.Millisecond)
		runTest()
	}, "Follow the README commands in another terminal.")
}

const base = "http://127.0.0.1:9092"

func runTest() {
	// 1. Lazy allocation: a request that never touches the session gets no
	// cookie and creates no store entry.
	body, cookie := get("/public", "")
	if body != "public" || cookie != "" {
		fail("anonymous request: body=%q cookie=%q, want no cookie", body, cookie)
	}
	fmt.Println("untouched request issued no cookie: OK")

	// 2. Before login there is no session to read.
	if body, _ = get("/profile", ""); body != "anonymous" {
		fail("pre-login profile: got %q, want %q", body, "anonymous")
	}

	// 3. Login rotates the id and stores a typed attribute; the old cookie the
	// client may have held is no longer valid.
	body, cookie = get("/login?name=alice", "stale-pre-auth-id")
	if body != "ok" || cookie == "" || cookie == "stale-pre-auth-id" {
		fail("login: body=%q cookie=%q, want a rotated id", body, cookie)
	}
	fmt.Println("login rotated the session id: OK")

	// 4. The next request reads the attribute back through the typed getter.
	if body, _ = get("/profile", cookie); body != "alice" {
		fail("profile: got %q, want %q", body, "alice")
	}
	fmt.Println("typed attribute survived the round trip: OK")

	// 5. Logout destroys the session; the cookie is expired and the id is dead.
	if body, _ = get("/logout", cookie); body != "bye" {
		fail("logout: got %q, want %q", body, "bye")
	}
	if body, _ = get("/profile", cookie); body != "anonymous" {
		fail("post-logout profile: got %q, want %q", body, "anonymous")
	}
	fmt.Println("logout invalidated the session: OK")

	// 6. Idle expiry: after the timeout with no intervening request, the
	// session is gone even though logout never ran.
	_, cookie = get("/login?name=bob", "")
	time.Sleep(idleTimeout + 500*time.Millisecond)
	if body, _ = get("/profile", cookie); body != "anonymous" {
		fail("expired profile: got %q, want %q", body, "anonymous")
	}
	fmt.Println("session expired after idle timeout: OK")

	fmt.Println("session example ok")
}

// get performs one GET, optionally carrying a session cookie, and returns the
// response body plus the session cookie set by the response (empty when none
// or when it was cleared).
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
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		fail("read %s: %v", path, err)
	}
	for _, c := range resp.Cookies() {
		if c.Name == "SESSION" && c.MaxAge >= 0 {
			sessionCookie = c.Value
		}
	}
	return string(b), sessionCookie
}

func fail(format string, args ...any) {
	err := fmt.Errorf(format, args...)
	log.Record(context.Background(), log.ErrorLevel, log.TagAppDef, 2, log.Err(err), log.Msgf(format, args...))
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
