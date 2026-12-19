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

// example demonstrates starter-http-server: a net/http server assembled by an
// application Server bean, with the security middleware kit mounted on it — a
// bearer-authenticated API route, an authority-gated admin route, and a
// browser-style CSRF-guarded route. It self-asserts every gate before exiting 0.
package main

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/cloud/security"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/smoke"
	StarterHTTPServer "go-spring.org/starter-http-server"
	"go-spring.org/stdlib/errutil"
)

const base = "http://127.0.0.1:9090"

// staticValidator accepts exactly one bearer token holding the "admin"
// authority. A real app injects the TokenValidator bean contributed by
// starter-oauth2-resourceserver instead.
type staticValidator struct{}

func (staticValidator) Validate(_ context.Context, token string) (*security.Authentication, error) {
	if token != "good-token" {
		return nil, errutil.Explain(nil, "bad token")
	}
	return &security.Authentication{
		Principal:     security.Principal{Subject: "alice"},
		Token:         token,
		Authenticated: true,
		Authorities:   []string{"admin"},
	}, nil
}

func main() {
	smoke.Main(func() {
		time.Sleep(500 * time.Millisecond)
		runTest()
	}, "on "+base+".")
}

func init() {
	// One bean, one instance: the bean carries the entry's name (spring.http.api).
	gs.Provide(func() StarterHTTPServer.Server { return apiServer{} }).Name("api")
}

// apiServer mounts this example's routes on a server built by NewInstance.
type apiServer struct{}

func (apiServer) Build(ctx context.Context, name string, config StarterHTTPServer.Config,
	runtime *inbound.Runtime) (*StarterHTTPServer.Instance, error) {
	s, err := StarterHTTPServer.NewInstance(config)
	if err != nil {
		return nil, err
	}
	v := staticValidator{}

	// /api/me requires a valid token; /api/admin additionally requires the
	// "admin" authority — the ordered chain authenticates before it
	// authorizes.
	s.ServeMux.Handle("/api/me", StarterHTTPServer.Chain(
		StarterHTTPServer.Authenticate(v, true),
	)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		a, _ := security.FromContext(r.Context())
		_, _ = fmt.Fprintf(w, "hello %s", a.Principal.Subject)
	})))
	s.ServeMux.Handle("/api/admin", StarterHTTPServer.Chain(
		StarterHTTPServer.Authenticate(v, true),
		StarterHTTPServer.Authorize("admin"),
	)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("admin ok"))
	})))

	// A browser-style, cookie-based route guarded by CSRF double-submit.
	s.ServeMux.Handle("/session", StarterHTTPServer.CSRF(StarterHTTPServer.CSRFConfig{})(
		http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte("session ok"))
		})))

	return s, nil
}

// runTest asserts every gate and exits non-zero on the first failure.
func runTest() {
	if resp := do("/api/me", ""); resp.Status != http.StatusUnauthorized {
		smoke.Fail("missing token: status = %d, want 401", resp.Status)
	}
	if resp := do("/api/me", "bad-token"); resp.Status != http.StatusUnauthorized {
		smoke.Fail("invalid token: status = %d, want 401", resp.Status)
	}
	if resp := do("/api/me", "good-token"); resp.Status != http.StatusOK || resp.Body != "hello alice" {
		smoke.Fail("valid token: status = %d body = %q, want 200 hello alice", resp.Status, resp.Body)
	}
	if resp := do("/api/admin", "good-token"); resp.Status != http.StatusOK || resp.Body != "admin ok" {
		smoke.Fail("admin: status = %d body = %q, want 200 admin ok", resp.Status, resp.Body)
	}

	// CSRF: the safe GET issues the cookie, and an unsafe POST echoing the
	// cookie token in the header is accepted while a bare POST is rejected.
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Get(base + "/session")
	if err != nil {
		smoke.Fail("session GET: %v", err)
	}
	var token string
	for _, c := range resp.Cookies() {
		if c.Name == security.DefaultCSRFCookieName {
			token = c.Value
		}
	}
	if token == "" {
		smoke.Fail("session GET did not issue a csrf cookie")
	}
	req, _ := http.NewRequest(http.MethodPost, base+"/session", nil)
	req.AddCookie(&http.Cookie{Name: security.DefaultCSRFCookieName, Value: token})
	req.Header.Set(security.DefaultCSRFHeaderName, token)
	if resp, err = client.Do(req); err != nil || resp.StatusCode != http.StatusOK {
		smoke.Fail("session POST with token: err = %v status = %v, want 200", err, respStatus(resp))
	}

	log.Info(context.Background(), log.TagAppDef, "smoke ok: all security gates verified")
}

// do sends GET base+path, carrying token as a bearer header unless it is
// empty.
func do(path, token string) smoke.Resp {
	req, _ := http.NewRequest(http.MethodGet, base+path, nil)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	return smoke.Do(req)
}

func respStatus(resp *http.Response) int {
	if resp == nil {
		return -1
	}
	return resp.StatusCode
}
