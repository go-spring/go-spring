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
// Command example is starter-go-zero/rest's example: the application exports
// the server itself and mounts its routes through the HandlerRegister it
// passes to StarterGoZeroREST.NewServer. The app self-asserts the route with
// a real HTTP client and exits non-zero on failure.
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/zeromicro/go-zero/rest"
	"go-spring.org/spring/gs"
	StarterGoZeroREST "go-spring.org/starter-go-zero/rest"
)

func init() {
	// The starter registers nothing; the application exports the server bean
	// and gates it on the address, like every other gs.Server.
	gs.Provide(NewServer, gs.IndexArg(0, gs.TagArg("${spring.go-zero.rest.server}"))).
		Export(gs.As[gs.Server]()).Condition(gs.OnProperty("spring.go-zero.rest.server.addr"))
}

// NewServer builds the server from ${spring.go-zero.rest.server} and mounts
// the example's routes on the native rest.Server.
func NewServer(cfg StarterGoZeroREST.Config) (*StarterGoZeroREST.Server, error) {
	return StarterGoZeroREST.NewServer(cfg, routes)
}

// routes owns the route table.
func routes(server *rest.Server) {
	server.AddRoute(rest.Route{
		Method: http.MethodGet,
		Path:   "/greet",
		Handler: func(w http.ResponseWriter, r *http.Request) {
			name := r.URL.Query().Get("name")
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]string{
				"message": "Hi, " + name,
			})
		},
	})
}

func main() {
	gs.RunSmoke(func() {
		time.Sleep(500 * time.Millisecond)
		runTest()
	}, "curl 'http://127.0.0.1:8888/greet?name=world'")
}

// runTest walks the example's route; fail exits non-zero.
func runTest() {
	const url = "http://127.0.0.1:8888/greet?name=world"
	resp, err := http.Get(url)
	if err != nil {
		fail("request %s: %v", url, err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	fmt.Println("Response from server:", string(body))
	if resp.StatusCode != http.StatusOK {
		fail("unexpected status for %s: got %d", url, resp.StatusCode)
	}
	var greetResp map[string]string
	if err := json.Unmarshal(body, &greetResp); err != nil {
		fail("invalid JSON from /greet: %v", err)
	}
	if greetResp["message"] != "Hi, world" {
		fail("unexpected /greet message: got %q", greetResp["message"])
	}
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "FAIL: "+format+"\n", args...)
	os.Exit(1)
}

func init() {
	var execDir string
	_, filename, _, ok := runtime.Caller(0)
	if ok {
		execDir = filepath.Dir(filename)
	}
	if err := os.Chdir(execDir); err != nil {
		panic(err)
	}
	workDir, err := os.Getwd()
	if err != nil {
		panic(err)
	}
	fmt.Println(workDir)
}
