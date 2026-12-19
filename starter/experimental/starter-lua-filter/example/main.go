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
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/smoke"
	StarterHTTPServer "go-spring.org/starter-http-server"
	StarterLuaFilter "go-spring.org/starter-lua-filter"
)

// apiServer is the net/http server's Server bean: the standard assembly, the
// business routes on its mux, and the mux wrapped by the Lua filter through
// HTTPServer.Handler so the filter sits in front of every route.
type apiServer struct {
	guard *StarterLuaFilter.Filter
}

func (d *apiServer) Build(ctx context.Context, name string, config StarterHTTPServer.Config, runtime *inbound.Runtime) (*StarterHTTPServer.Instance, error) {
	s, err := StarterHTTPServer.NewInstance(config)
	if err != nil {
		return nil, err
	}
	guardFilter = d.guard
	s.ServeMux.HandleFunc("/hello", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("hello"))
	})
	s.ServeMux.HandleFunc("/admin", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("admin ok"))
	})
	s.HTTPServer.Handler = d.guard.Wrap(s.ServeMux)
	return s, nil
}

func init() {
	// The net/http server's Server bean wraps the business mux with the
	// "guard" Lua filter, so every request passes through the Lua script first
	// — regardless of the web framework behind it.
	gs.Provide(func(guard *StarterLuaFilter.Filter) StarterHTTPServer.Server {
		return &apiServer{guard}
	}, gs.TagArg("guard")).Name("api")
}

func main() {
	smoke.Main(func() {
		time.Sleep(time.Millisecond * 500)
		runTest()
	}, "Follow the README commands in another terminal.")

	// Example usage:
	//
	// ~ curl -i http://127.0.0.1:9090/hello
	// HTTP/1.1 200 OK
	// X-Lua-Filter: guard
	// hello
	//
	// ~ curl -i http://127.0.0.1:9090/admin
	// HTTP/1.1 403 Forbidden
	// forbidden: bad token
	//
	// ~ curl -i -H 'X-Token: sesame' http://127.0.0.1:9090/admin
	// HTTP/1.1 200 OK
	// admin ok
}

// guardFilter is captured at wiring time so runTest can trigger a hot reload.
var guardFilter *StarterLuaFilter.Filter

// scriptPath is a runtime-owned copy of the Lua script, so the hot-reload demo
// can rewrite it without touching the checked-in fixture.
var scriptPath string

func runTest() {
	// Feature 1: a normal request passes and carries the header the Lua filter
	// injected on every response.
	resp := do(http.MethodGet, "/hello", "")
	if resp.Status != 200 || resp.Body != "hello" || resp.Header.Get("X-Lua-Filter") != "guard" {
		smoke.Fail("hello: status=%d hdr=%q body=%q", resp.Status, resp.Header.Get("X-Lua-Filter"), resp.Body)
	}

	// Feature 2: the filter short-circuits /admin without the token — the
	// business handler is never reached.
	resp = do(http.MethodGet, "/admin", "")
	if resp.Status != 403 {
		smoke.Fail("admin without token: expected 403, got %d body=%q", resp.Status, resp.Body)
	}

	// Feature 3: the same path passes once the script's condition is satisfied.
	resp = do(http.MethodGet, "/admin", "sesame")
	if resp.Status != 200 || resp.Body != "admin ok" {
		smoke.Fail("admin with token: status=%d body=%q", resp.Status, resp.Body)
	}

	// Feature 4: hot reload — rewrite the script to also gate /hello, then
	// reload it at runtime. Subsequent requests pick up the new rules without a
	// restart. A bad edit would fail Reload and leave the running script intact.
	rewriteScript(`resp.set_header("X-Lua-Filter", "guard")
if req.path == "/hello" then
    deny(403, "hello disabled")
    return
end
`)
	if err := guardFilter.Reload(); err != nil {
		smoke.Fail("reload failed: %v", err)
	}
	resp = do(http.MethodGet, "/hello", "")
	if resp.Status != 403 {
		smoke.Fail("hello after reload: expected 403, got %d body=%q", resp.Status, resp.Body)
	}

	fmt.Println("Response from server: lua filter allowed /hello, blocked /admin, then blocked /hello after hot reload")
}

// do sends a body-less request to the server and returns its answer. token,
// when non-empty, is sent as X-Token; the filter's header is on the answer.
func do(method, path, token string) smoke.Resp {
	req, _ := http.NewRequest(method, "http://127.0.0.1:9090"+path, nil)
	if token != "" {
		req.Header.Set("X-Token", token)
	}
	return smoke.Do(req)
}

// ----------------------------------------------------------------------------
// Change working directory
// ----------------------------------------------------------------------------

// init sets the working directory to the directory where this source file
// resides, then seeds a writable copy of the Lua script and points the starter
// at it via a GS_ environment override, so the hot-reload demo can rewrite the
// script without mutating the checked-in fixture.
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

	src, err := os.ReadFile("./scripts/guard.lua")
	if err != nil {
		panic(err)
	}
	f, err := os.CreateTemp("", "guard-*.lua")
	if err != nil {
		panic(err)
	}
	if _, err := f.Write(src); err != nil {
		panic(err)
	}
	_ = f.Close()
	scriptPath = f.Name()

	// GS_SPRING_LUA_FILTER_INSTANCES_GUARD_SCRIPT overrides
	// spring.lua.filter.instances.guard.script from app.properties.
	if err := os.Setenv("GS_SPRING_LUA_FILTER_INSTANCES_GUARD_SCRIPT", scriptPath); err != nil {
		panic(err)
	}
}

// rewriteScript replaces the runtime script file's contents, staging a new
// version for the next Reload.
func rewriteScript(src string) {
	if err := os.WriteFile(scriptPath, []byte(src), 0o600); err != nil {
		smoke.Fail("rewrite script: %v", err)
	}
}
