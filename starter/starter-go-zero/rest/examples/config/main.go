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
//   - the Server bean is not a second config path; it contributes rest.RunOption
//     values that go-zero expresses in code, such as a custom 404 handler.
//
// The app self-asserts both paths and exits non-zero on failure.
package main

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"context"

	"github.com/zeromicro/go-zero/rest"
	"github.com/zeromicro/go-zero/rest/httpx"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/smoke"
	StarterGoZeroREST "go-spring.org/starter-go-zero/rest"
)

const addr = "127.0.0.1:8888"

func init() {
	// The native config file owns RestConf. RunOptions have no config-file
	// form, so the Server bean contributes them.
	gs.Provide(func() StarterGoZeroREST.Server { return apiServer{} }).Name("go-zero-rest")
}

// apiServer mounts this example's routes on a server built by NewInstance,
// which it hands the custom 404 handler.
type apiServer struct{}

func (apiServer) Build(_ context.Context, _ string, config StarterGoZeroREST.Config, _ *inbound.Runtime) (*StarterGoZeroREST.Instance, error) {
	instance, err := StarterGoZeroREST.NewInstance(config, nil,
		rest.WithNotFoundHandler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/plain")
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, "custom not found")
		})))
	if err != nil {
		return nil, err
	}
	s := instance.REST
	s.AddRoute(rest.Route{Method: http.MethodGet, Path: "/ok", Handler: ok})
	s.AddRoute(rest.Route{Method: http.MethodPost, Path: "/echo", Handler: echo})
	return instance, nil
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
	smoke.Main(func() {
		smoke.WaitReady("http://"+addr+"/ok", 8*time.Second)
		runTest()
		fmt.Println("SMOKE OK")
	}, "curl -i http://127.0.0.1:8888/ok")
}

func runTest() {
	// The route mounted by the Server bean.
	smoke.Get("http://" + addr + "/ok").AssertStatus(http.StatusOK)

	// The custom 404 comes from the Server bean, not from a starter key.
	resp := smoke.Get("http://" + addr + "/missing").AssertStatus(http.StatusNotFound)
	if !strings.Contains(resp.Body, "custom not found") {
		smoke.Fail("custom 404: got %q", resp.Body)
	}
	fmt.Println("custom 404:", resp.Body)

	// MaxBytes: 64 in conf/api.yaml is a native RestConf field, enforced by
	// go-zero's middleware before the handler runs.
	smoke.Post("http://"+addr+"/echo", "text/plain", strings.Repeat("x", 100)).
		AssertStatus(http.StatusRequestEntityTooLarge)
	fmt.Println("oversized body rejected by native MaxBytes")

	// A body under the cap reaches the handler.
	var got struct {
		Bytes int `json:"bytes"`
	}
	echo := smoke.Post("http://"+addr+"/echo", "text/plain", "hello").AssertStatus(http.StatusOK)
	echo.JSON(&got)
	if got.Bytes != 5 {
		smoke.Fail("echo: got %d bytes, want 5", got.Bytes)
	}
	fmt.Println("small body reached the handler:", echo.Body)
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
