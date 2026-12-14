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

// Command example-per-server shows the PER-SERVER registration shape: two
// configured instances, each selecting its own NAMED RegisterFunc bean via the
// entry's ${register-func} key. There is no single dispatching function and no
// container-wide default — selection is explicit config, so neither instance
// can pick up the other's routes by accident.
//
// Contrast with the sibling example (examples/multi-server-dispatch), which
// uses ONE RegisterFunc bean that dispatches on the name it is handed.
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

	"github.com/cloudwego/hertz/pkg/app"
	"go-spring.org/spring/gs"
	StarterHertz "go-spring.org/starter-hertz"
)

func init() {
	// Two named RegisterFunc beans, each owning one instance's routes. Each
	// entry names its bean via spring.hertz.<name>.register-func, so selection is
	// explicit and neither server can accidentally use the other's function.
	gs.Provide(func() StarterHertz.RegisterFunc {
		return func(_ string, s *StarterHertz.Server) error {
			s.Hertz().GET("/whoami", func(_ context.Context, c *app.RequestContext) { c.String(http.StatusOK, "api") })
			return nil
		}
	}).Name("apiRegister").Caller(1)

	gs.Provide(func() StarterHertz.RegisterFunc {
		return func(_ string, s *StarterHertz.Server) error {
			s.Hertz().GET("/whoami", func(_ context.Context, c *app.RequestContext) { c.String(http.StatusOK, "admin") })
			return nil
		}
	}).Name("adminRegister").Caller(1)
}

const (
	apiAddr   = "127.0.0.1:18005"
	adminAddr = "127.0.0.1:18006"
)

func main() {
	gs.RunSmoke(func() {
		time.Sleep(500 * time.Millisecond)
		runTest()
	}, "curl http://127.0.0.1:18005/whoami ; curl http://127.0.0.1:18006/whoami")
}

// runTest proves each instance ran its OWN RegisterFunc bean; fail exits
// non-zero.
func runTest() {
	assertWhoami("http://"+apiAddr+"/whoami", "api")
	assertWhoami("http://"+adminAddr+"/whoami", "admin")

	// The marker check.sh greps: a green exit alone would also cover a process
	// that shut down before the assertions ran.
	fmt.Println("SMOKE OK")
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
