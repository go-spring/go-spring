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

// Command example-per-server shows the PER-SERVER shape: two configured
// instances with different routes, each built by the Server bean that
// carries its own name. A bean only ever serves the entry it is named after,
// so neither instance can pick up the other's routes by accident. This is the
// shape for servers whose routes differ: a server never branches on the name
// it is handed.
//
// Contrast with the sibling example (examples/multi-server-shared-routes),
// which gives both instances the same server type because their routes match.
package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/gin-gonic/gin"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/smoke"
	StarterGin "go-spring.org/starter-gin"
)

func init() {
	// Two Server beans (server.go), each owning one instance's assembly:
	// the bean named api serves spring.gin.api, the one named admin serves
	// spring.gin.admin.
	gs.Provide(func() StarterGin.Server { return apiServer{} }).Name("api")
	gs.Provide(func() StarterGin.Server { return adminServer{} }).Name("admin")
}

type apiServer struct{}

func (apiServer) Build(ctx context.Context, name string, config StarterGin.Config, runtime *inbound.Runtime) (*StarterGin.Instance, error) {
	s, err := StarterGin.NewInstance(config)
	if err != nil {
		return nil, err
	}
	s.Engine.GET("/whoami", func(c *gin.Context) { c.String(http.StatusOK, "api") })
	return s, nil
}

type adminServer struct{}

func (adminServer) Build(ctx context.Context, name string, config StarterGin.Config, runtime *inbound.Runtime) (*StarterGin.Instance, error) {
	s, err := StarterGin.NewInstance(config)
	if err != nil {
		return nil, err
	}
	s.Engine.GET("/whoami", func(c *gin.Context) { c.String(http.StatusOK, "admin") })
	return s, nil
}

const (
	apiAddr   = "127.0.0.1:18001"
	adminAddr = "127.0.0.1:18002"
)

func main() {
	smoke.Main(func() {
		smoke.WaitReady("http://"+apiAddr, 5*time.Second)
		runTest()
	}, "curl http://127.0.0.1:18001/whoami ; curl http://127.0.0.1:18002/whoami")
}

// runTest proves each instance was built by its OWN Server bean; fail exits
// non-zero.
func runTest() {
	assertWhoami("http://"+apiAddr+"/whoami", "api")
	assertWhoami("http://"+adminAddr+"/whoami", "admin")

	// The marker check.sh greps: a green exit alone would also cover a process
	// that shut down before the assertions ran.
	fmt.Println("SMOKE OK")
}

// assertWhoami fails unless url answers want: the Server bean named after the
// entry built that instance, so a server can only answer with its own name.
func assertWhoami(url, want string) {
	smoke.Get(url).AssertStatus(http.StatusOK).AssertBody(want)
	fmt.Printf("%s -> %s\n", url, want)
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
