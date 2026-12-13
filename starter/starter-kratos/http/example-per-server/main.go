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

// Command example-per-server shows the PER-SERVER registration shape for the
// kratos HTTP starter: two instances, each selecting its own NAMED RegisterFunc
// bean via ${register-func}. Each bean mounts /whoami answering with its tag,
// so the client can prove which bean each instance ran.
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

	"go-spring.org/spring/gs"
	StarterKratosHTTP "go-spring.org/starter-kratos/http"
)

func init() {
	gs.Provide(func() StarterKratosHTTP.RegisterFunc {
		return func(_ string, s *StarterKratosHTTP.Server) error {
			s.HTTP().HandleFunc("/whoami", func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte("api"))
			})
			return nil
		}
	}).Name("apiRegister").Caller(1)

	gs.Provide(func() StarterKratosHTTP.RegisterFunc {
		return func(_ string, s *StarterKratosHTTP.Server) error {
			s.HTTP().HandleFunc("/whoami", func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte("admin"))
			})
			return nil
		}
	}).Name("adminRegister").Caller(1)
}

const (
	apiAddr   = "127.0.0.1:18061"
	adminAddr = "127.0.0.1:18062"
)

func main() {
	gs.RunSmoke(func() {
		time.Sleep(500 * time.Millisecond)
		runTest()
	}, "curl http://127.0.0.1:18061/whoami ; curl http://127.0.0.1:18062/whoami")
}

func runTest() {
	assertWhoami("http://"+apiAddr+"/whoami", "api")
	assertWhoami("http://"+adminAddr+"/whoami", "admin")
}

func assertWhoami(url, want string) {
	resp, err := http.Get(url) //nolint:gosec // the example dials its own server
	if err != nil {
		fail("request %s: %v", url, err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		fail("unexpected status for %s: got %d", url, resp.StatusCode)
	}
	if got := strings.TrimSpace(string(body)); got != want {
		fail("%s answered %q, want %q (wrong RegisterFunc bean selected)", url, got, want)
	}
	fmt.Printf("%s -> %s\n", url, want)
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
