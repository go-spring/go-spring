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

// Command example shows the family-level selection shape: two configured
// instances built by ONE Driver bean, chosen once by spring.echo.default-driver
// so neither entry writes a driver key. A Driver never branches on the name it
// is handed, so both servers mount the same routes; what differs between them
// is Config — here, the address. The app self-asserts both and exits non-zero
// on failure.
//
// Contrast with the sibling example (examples/multi-server-named-driver), which
// gives each instance its own Driver bean and selects it per entry.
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
	StarterEcho "go-spring.org/starter-echo"
)

func init() {
	// One Driver for the whole family: the entries cite it through
	// spring.echo.default-driver (conf/app.properties), not per entry.
	gs.Provide(func() StarterEcho.Driver { return appDriver{} }).Name("app")
}

func main() {
	gs.RunSmoke(func() {
		time.Sleep(500 * time.Millisecond)
		runTest()
	}, "curl http://127.0.0.1:8023/echo/echo ; curl http://127.0.0.1:8024/greet?name=world")
}

const (
	apiBase   = "http://127.0.0.1:8023"
	adminBase = "http://127.0.0.1:8024"
)

// runTest walks both instances' routes; fail exits non-zero.
func runTest() {
	_, body := get(apiBase + "/echo/echo")
	assertBody(body, `{"message":"Hello, echo"}`)
	_, body = get(apiBase + "/greet?name=world")
	assertBody(body, `{"message":"Hi, world"}`)

	// The same Driver built the admin instance: same routes, same middleware,
	// its own port (the one thing Config says differently).
	_, body = get(adminBase + "/echo/echo")
	assertBody(body, `{"message":"Hello, echo"}`)
	_, body = get(adminBase + "/greet?name=world")
	assertBody(body, `{"message":"Hi, world"}`)

	// The marker check.sh greps: a green exit alone would also cover a process
	// that shut down before the assertions ran.
	fmt.Println("SMOKE OK")
}

// get performs the request and fails unless the response is 200 and carries
// the application's middleware header — on either instance, since one Driver
// built both.
func get(url string) (*http.Response, []byte) {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		fail("build request %s: %v", url, err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		fail("request %s: %v", url, err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		fail("unexpected status for %s: got %d", url, resp.StatusCode)
	}
	if got := resp.Header.Get("X-App"); got != "go-spring" {
		fail("missing X-App header on %s: got %q", url, got)
	}
	return resp, body
}

func assertBody(got []byte, want string) {
	if strings.TrimSpace(string(got)) != want {
		fail("unexpected body: got %s want %s", got, want)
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
