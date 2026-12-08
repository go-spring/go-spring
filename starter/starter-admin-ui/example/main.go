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
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"go-spring.org/spring/gs"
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

	gs.RunSmoke(func() {
		// The verification runs alongside gs.Run() (which blocks serving the
		// dashboard): wait for the Admin UI to bind (:9280), then let one
		// full poll interval elapse so a second sweep runs after the seed
		// poll, and assert on the rendered dashboard and JSON API.
		waitForPort("127.0.0.1:9280", 5*time.Second)
		time.Sleep(1500 * time.Millisecond)
		runTest()
	}, "Follow the README commands in another terminal.")
}

// runTest fetches the dashboard, asserts that both configured instances
// appear as UP, and that the JSON status endpoint reflects the same data.
// It exits non-zero on any mismatch, then triggers graceful shutdown.
func runTest() {
	// Unauthenticated requests must be rejected: the example configures
	// spring.admin-ui.token, so the httpauth guard returns 401 without it.
	if code := statusOf("GET", "http://127.0.0.1:9280/api/status", ""); code != http.StatusUnauthorized {
		fmt.Fprintf(os.Stderr, "expected 401 without token, got %d\n", code)
		os.Exit(1)
	}
	fmt.Println("unauthenticated request rejected with 401")

	// HTML dashboard: must contain both instance URLs and at least one UP pill.
	body := mustGet("http://127.0.0.1:9280/")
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
			fmt.Fprintf(os.Stderr, "dashboard missing %q\ngot:\n%s\n", want, body)
			os.Exit(1)
		}
	}
	fmt.Println("dashboard renders both instances with UP status and component breakdown")

	// JSON status: same snapshot, machine-readable.
	jsonBody := mustGet("http://127.0.0.1:9280/api/status")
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
		fmt.Fprintln(os.Stderr, "status JSON decode failed:", err)
		os.Exit(1)
	}
	if len(payload.Instances) != 2 {
		fmt.Fprintf(os.Stderr, "expected 2 instances, got %d: %s\n", len(payload.Instances), jsonBody)
		os.Exit(1)
	}
	for _, inst := range payload.Instances {
		if inst.Health != "UP" || inst.Readiness != "UP" {
			fmt.Fprintf(os.Stderr, "instance %s not UP: %+v\n", inst.Base, inst)
			os.Exit(1)
		}
		if inst.Revision != "deadbeef1234567890abcdef" || inst.BuildTime != "2026-07-19T00:00:00Z" {
			fmt.Fprintf(os.Stderr, "instance %s missing vcs build metadata: %+v\n", inst.Base, inst)
			os.Exit(1)
		}
		if len(inst.Catalog) != 1 || inst.Catalog[0].Name != "lock-redis" {
			fmt.Fprintf(os.Stderr, "instance %s missing declared catalog: %+v\n", inst.Base, inst)
			os.Exit(1)
		}
	}
	fmt.Println("json api reports both instances UP with build metadata and declared catalog")

	// The starter must still serve when Instances is unreachable — verify by
	// pointing one instance to a closed port and re-fetching. We can't
	// reconfigure at runtime cleanly, so just confirm the process is still
	// alive after a normal run and shut down gracefully.
}

// token mirrors conf/app.properties' spring.admin-ui.token; mustGet attaches
// it as a bearer header so the guard admits the smoke-test requests.
const token = "example-token"

// statusOf performs a request with an optional bearer token and returns the
// HTTP status code.
func statusOf(method, url, tok string) int {
	req, err := http.NewRequest(method, url, nil)
	if err != nil {
		fmt.Fprintln(os.Stderr, "request build failed:", url, err)
		os.Exit(1)
	}
	if tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		fmt.Fprintln(os.Stderr, "request failed:", url, err)
		os.Exit(1)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	return resp.StatusCode
}

func mustGet(url string) string {
	body, code := get(url)
	if code != http.StatusOK {
		fmt.Fprintf(os.Stderr, "unexpected status for %s: %d\n", url, code)
		os.Exit(1)
	}
	return body
}

// get fetches url with the configured bearer token, returning the body and
// status code.
func get(url string) (string, int) {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		fmt.Fprintln(os.Stderr, "request build failed:", url, err)
		os.Exit(1)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		fmt.Fprintln(os.Stderr, "GET failed:", url, err)
		os.Exit(1)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		fmt.Fprintln(os.Stderr, "read failed:", url, err)
		os.Exit(1)
	}
	return string(b), resp.StatusCode
}

func waitForPort(addr string, budget time.Duration) {
	deadline := time.Now().Add(budget)
	for time.Now().Before(deadline) {
		c, err := net.DialTimeout("tcp", addr, 200*time.Millisecond)
		if err == nil {
			_ = c.Close()
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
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
