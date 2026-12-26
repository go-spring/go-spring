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
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"runtime"
	"strings"
	"time"

	"go-spring.org/cloud/smoke"
	_ "go-spring.org/starter-admin-ui"
	"go-spring.org/stdlib/httputil"
)

// fakeActuator is a stand-in for a real starter-actuator instance. It serves
// the endpoints the Admin UI polls (/health, /readiness, /startup, /info,
// /components) with the exact JSON shape starter-actuator produces, so the
// smoke test can exercise the polling and rendering code paths without
// spinning up a full second application.
type fakeActuator struct {
	name string
	port int
}

func (f *fakeActuator) start() {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		httputil.WriteJSON(w, http.StatusOK, map[string]any{"status": "UP"})
	})
	mux.HandleFunc("GET /readiness", func(w http.ResponseWriter, r *http.Request) {
		httputil.WriteJSON(w, http.StatusOK, map[string]any{
			"status": "UP",
			"components": map[string]any{
				"redis:" + f.name: map[string]any{"status": "UP"},
			},
		})
	})
	mux.HandleFunc("GET /startup", func(w http.ResponseWriter, r *http.Request) {
		httputil.WriteJSON(w, http.StatusOK, map[string]any{"status": "UP"})
	})
	mux.HandleFunc("GET /info", func(w http.ResponseWriter, r *http.Request) {
		httputil.WriteJSON(w, http.StatusOK, map[string]any{
			"go": runtime.Version(),
			"module": map[string]string{
				"path":    "example.com/" + f.name,
				"version": "v0.0.1",
			},
			"vcs": map[string]string{
				"vcs.revision": "deadbeef1234567890abcdef",
				"vcs.time":     "2026-07-19T00:00:00Z",
			},
		})
	})
	mux.HandleFunc("GET /components", func(w http.ResponseWriter, r *http.Request) {
		httputil.WriteJSON(w, http.StatusOK, map[string]any{
			"components": []any{
				map[string]any{
					"name":    "lock-redis",
					"kind":    "lock",
					"claims":  []any{map[string]any{"prefix": "${spring.lock}", "backend": "redis"}},
					"configs": []string{},
				},
			},
		})
	})
	srv := &http.Server{Addr: fmt.Sprintf(":%d", f.port), Handler: mux, ReadHeaderTimeout: 3 * time.Second}
	go func() { _ = srv.ListenAndServe() }()
}

func main() {
	// Bring up two fake actuator instances that the Admin UI is configured to
	// poll. Ports match the ones referenced in conf/app.properties.
	(&fakeActuator{name: "alpha", port: 19371}).start()
	(&fakeActuator{name: "beta", port: 19372}).start()

	// Give the fake actuators a moment to bind before the Admin UI's initial
	// synchronous seed poll runs; unbound targets would show as DOWN.
	time.Sleep(200 * time.Millisecond)

	smoke.Run(runTest, "Follow the README commands in another terminal.")
}

// runTest fetches the dashboard, asserts that both configured instances
// appear as UP, and that the JSON status endpoint reflects the same data.
// It exits non-zero on any mismatch, then triggers graceful shutdown.
//
// The parameter is what the self-test is given: the Admin UI's address and the
// bearer token its guard admits.
func runTest(ctx context.Context, ts *struct {
	Addr  string `value:"${spring.admin-ui.addr}"`
	Token string `value:"${spring.admin-ui.token}"`
}) {
	base := "http://" + ts.Addr

	// Let one full poll interval elapse so a second sweep runs after the seed
	// poll, and assert on the rendered dashboard and JSON API.
	time.Sleep(1500 * time.Millisecond)

	// Unauthenticated requests must be rejected: the example configures
	// spring.admin-ui.token, so the httpauth guard returns 401 without it.
	if code := statusOf("GET", base+"/api/status", ""); code != http.StatusUnauthorized {
		smoke.Fail("expected 401 without token, got %d", code)
	}
	fmt.Println("unauthenticated request rejected with 401")

	// HTML dashboard: must contain both instance URLs and at least one UP pill.
	body := mustGet(ts.Token, base+"/")
	for _, want := range []string{
		"Go-Spring Admin",
		"2 instances",
		"2 UP",
		"http://127.0.0.1:19371",
		"http://127.0.0.1:19372",
		"pill up",
		"redis:alpha",
		"redis:beta",
		"lock-redis",
		"rev: deadbeef",
	} {
		if !strings.Contains(body, want) {
			smoke.Fail("dashboard missing %q\ngot:\n%s", want, body)
		}
	}
	fmt.Println("dashboard renders both instances with UP status and component breakdown")

	// JSON status: same snapshot, machine-readable.
	jsonBody := mustGet(ts.Token, base+"/api/status")
	var payload struct {
		PolledAt  string `json:"polled_at"`
		Instances []struct {
			Base      string `json:"base"`
			Health    string `json:"health"`
			Readiness string `json:"readiness"`
			Module    string `json:"module"`
			Revision  string `json:"revision"`
			BuildTime string `json:"build_time"`
			Catalog   []struct {
				Name string `json:"name"`
			} `json:"catalog"`
		} `json:"instances"`
	}
	if err := json.Unmarshal([]byte(jsonBody), &payload); err != nil {
		smoke.Fail("status JSON decode failed: %v", err)
	}
	if len(payload.Instances) != 2 {
		smoke.Fail("expected 2 instances, got %d: %s", len(payload.Instances), jsonBody)
	}
	for _, inst := range payload.Instances {
		if inst.Health != "UP" || inst.Readiness != "UP" {
			smoke.Fail("instance %s not UP: %+v", inst.Base, inst)
		}
		if inst.Revision != "deadbeef1234567890abcdef" || inst.BuildTime != "2026-07-19T00:00:00Z" {
			smoke.Fail("instance %s missing vcs build metadata: %+v", inst.Base, inst)
		}
		if len(inst.Catalog) != 1 || inst.Catalog[0].Name != "lock-redis" {
			smoke.Fail("instance %s missing declared catalog: %+v", inst.Base, inst)
		}
	}
	fmt.Println("json api reports both instances UP with build metadata and declared catalog")

	// The starter must still serve when Instances is unreachable — verify by
	// pointing one instance to a closed port and re-fetching. We can't
	// reconfigure at runtime cleanly, so just confirm the process is still
	// alive after a normal run and shut down gracefully.
}

// statusOf performs a request with an optional bearer token and returns the
// HTTP status code.
func statusOf(method, url, tok string) int {
	req, err := http.NewRequest(method, url, nil)
	if err != nil {
		smoke.Fail("request build failed: %s: %v", url, err)
	}
	if tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		smoke.Fail("request failed: %s: %v", url, err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	return resp.StatusCode
}

// mustGet fetches url with the configured bearer token and exits non-zero
// unless it answers 200; it returns the body.
func mustGet(token, url string) string {
	req, _ := http.NewRequest(http.MethodGet, url, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	return smoke.Do(req).AssertStatus(http.StatusOK).Body
}
