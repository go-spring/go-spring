/*
 * Copyright 2025 The Go-Spring Authors.
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *           https://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

package StarterSessionMemory

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"go-spring.org/cloud/experimental/session"
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/testing/assert"
)

type wired struct {
	Store session.SessionStore `autowire:"demo"`
}

// app mounts a session.Manager over the wired store: /set stores the ?user=
// value and issues the cookie, /get reads it back ("-" when absent).
func app(store session.SessionStore) http.Handler {
	mgr, err := session.NewManager(store, session.Options{}, nil)
	if err != nil {
		panic(err)
	}
	mux := http.NewServeMux()
	mux.Handle("/set", mgr.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s, _ := session.FromContext(r.Context())
		session.Set(s, "user", r.URL.Query().Get("user"))
	})))
	mux.Handle("/get", mgr.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s, _ := session.FromContext(r.Context())
		if v, ok, _ := session.Get[string](s, "user"); ok {
			_, _ = w.Write([]byte(v))
			return
		}
		_, _ = w.Write([]byte("-"))
	})))
	return mux
}

// login performs one /set and returns the session cookie it issued.
func login(t *testing.T, h http.Handler) *http.Cookie {
	t.Helper()
	resp := httptest.NewRecorder()
	h.ServeHTTP(resp, httptest.NewRequest(http.MethodGet, "/set?user=alice", nil))
	for _, c := range resp.Result().Cookies() {
		if c.Name == "SESSION" {
			return c
		}
	}
	t.Fatal("/set issued no session cookie")
	return nil
}

// profile performs one /get carrying the cookie and returns the body.
func profile(h http.Handler, c *http.Cookie) string {
	req := httptest.NewRequest(http.MethodGet, "/get", nil)
	if c != nil {
		req.AddCookie(c)
	}
	resp := httptest.NewRecorder()
	h.ServeHTTP(resp, req)
	return resp.Body.String()
}

// TestWired_Store proves the instance is exported as a session.SessionStore
// under its bare name and round-trips a session through the Manager, with
// Delete (logout) making the id dead.
func TestWired_Store(t *testing.T) {
	gs.Web(false).Configure(func(app gs.App) {
		app.Property("spring.session.demo.backend", "memory")
	}).RunTest(t, func(w *wired) {
		assert.That(t, w.Store != nil).True()
		h := app(w.Store)

		c := login(t, h)
		assert.That(t, profile(h, c)).Equal("alice")
		assert.That(t, profile(h, nil)).Equal("-")

		assert.Error(t, w.Store.Delete(context.Background(), c.Value)).Nil()
		assert.That(t, profile(h, c)).Equal("-")
	})
}

// TestWired_CleanInterval proves clean-interval is accepted beside backend and
// that the destroy hook may run more than once (the container's fallback stop
// repeats PreStop).
func TestWired_CleanInterval(t *testing.T) {
	gs.Web(false).Configure(func(app gs.App) {
		app.Property("spring.session.demo.backend", "memory")
		app.Property("spring.session.demo.clean-interval", "10ms")
	}).RunTest(t, func(w *wired) {
		h := app(w.Store)
		assert.That(t, profile(h, login(t, h))).Equal("alice")

		bean, ok := w.Store.(*storeBean)
		assert.That(t, ok).True()
		assert.Error(t, bean.Close()).Nil()
		assert.Error(t, bean.Close()).Nil()
	})
}
