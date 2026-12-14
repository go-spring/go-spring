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

// Command examples/config shows the starter's one configuration path and its
// one native code hook:
//
//   - conf/api.yaml is go-zero's own RestConf: timeouts, MaxBytes, middleware
//     switches and the rest of the native fields. The starter mirrors none of
//     them as Go-Spring keys.
//   - OptionsFunc is not a second config path; it contributes rest.RunOption
//     values that go-zero expresses in code, such as a custom 404 handler.
//
// The app self-asserts both paths and exits non-zero on failure.
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/zeromicro/go-zero/rest"
	"github.com/zeromicro/go-zero/rest/httpx"
	"go-spring.org/spring/gs"
	StarterGoZeroREST "go-spring.org/starter-go-zero/rest"
)

const addr = "127.0.0.1:8888"

func init() {
	// The native config file owns RestConf. RunOptions have no config-file
	// form, so the application contributes them here.
	gs.Provide(func() StarterGoZeroREST.OptionsFunc {
		return func(StarterGoZeroREST.Config) ([]rest.RunOption, error) {
			return []rest.RunOption{
				rest.WithNotFoundHandler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					w.Header().Set("Content-Type", "text/plain")
					w.WriteHeader(http.StatusNotFound)
					_, _ = io.WriteString(w, "custom not found")
				})),
			}, nil
		}
	}).Caller(1)

	gs.Provide(func() StarterGoZeroREST.RegisterFunc {
		return func(_ string, s *rest.Server) error {
			s.AddRoute(rest.Route{Method: http.MethodGet, Path: "/ok", Handler: ok})
			s.AddRoute(rest.Route{Method: http.MethodPost, Path: "/echo", Handler: echo})
			return nil
		}
	}).Caller(1)
}

func ok(w http.ResponseWriter, _ *http.Request) {
	httpx.OkJson(w, map[string]string{"message": "ok"})
}

// echo reports how many bytes the native MaxBytes middleware let through.
func echo(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		httpx.Error(w, err)
		return
	}
	httpx.OkJson(w, map[string]any{"bytes": len(body)})
}

func main() {
	gs.RunSmoke(func() {
		waitForServer()
		runTest()
		fmt.Println("SMOKE OK")
	}, "curl -i http://127.0.0.1:8888/ok")
}

func runTest() {
	// The route mounted by the RegisterFunc.
	get("GET", "/ok", "", http.StatusOK)

	// The custom 404 comes from OptionsFunc, not from a starter key.
	body := get("GET", "/missing", "", http.StatusNotFound)
	if !strings.Contains(body, "custom not found") {
		fail("custom 404: got %q", body)
	}
	fmt.Println("custom 404:", body)

	// MaxBytes: 64 in conf/api.yaml is a native RestConf field, enforced by
	// go-zero's middleware before the handler runs.
	get("POST", "/echo", strings.Repeat("x", 100), http.StatusRequestEntityTooLarge)
	fmt.Println("oversized body rejected by native MaxBytes")

	// A body under the cap reaches the handler.
	body = get("POST", "/echo", "hello", http.StatusOK)
	var got struct {
		Bytes int `json:"bytes"`
	}
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		fail("decode echo response %q: %v", body, err)
	}
	if got.Bytes != 5 {
		fail("echo: got %d bytes, want 5", got.Bytes)
	}
	fmt.Println("small body reached the handler:", body)
}

// get performs one request and asserts its status, returning the body.
func get(method, path, payload string, want int) string {
	req, err := http.NewRequest(method, "http://"+addr+path, strings.NewReader(payload))
	if err != nil {
		fail("build request %s %s: %v", method, path, err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		fail("request %s %s: %v", method, path, err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != want {
		fail("%s %s: got status %d want %d (%s)", method, path, resp.StatusCode, want, body)
	}
	return string(body)
}

// waitForServer polls /ok until the listener is up.
func waitForServer() {
	deadline := time.Now().Add(8 * time.Second)
	for {
		resp, err := http.Get("http://" + addr + "/ok")
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return
			}
		}
		if time.Now().After(deadline) {
			fail("server did not become ready: %v", err)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "FAIL: "+format+"\n", args...)
	os.Exit(1)
}

// init sets the working directory to this source file's directory, so relative
// config loading works from any cwd.
func init() {
	var execDir string
	_, filename, _, ok := runtime.Caller(0)
	if ok {
		execDir = filepath.Dir(filename)
	}
	if err := os.Chdir(execDir); err != nil {
		panic(err)
	}
}
