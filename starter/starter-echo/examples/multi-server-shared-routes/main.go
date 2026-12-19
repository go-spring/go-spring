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

// Command example shows the shared-routes shape: two configured instances
// with the same routes and middleware. Each entry still gets its own
// Server bean — the bean must carry the entry's name — but both beans
// are the same appServer type, so the assembly is written once. A
// Server never branches on the name it is handed; what differs between
// the two servers is Config — here, the address. The app self-asserts both
// and exits non-zero on failure.
//
// Contrast with the sibling example (examples/multi-server-different-routes),
// which gives each instance a server of its own because their routes differ.
package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/labstack/echo/v4"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/smoke"
	StarterEcho "go-spring.org/starter-echo"
)

func init() {
	// One server type, two beans: each entry needs a Server bean named
	// after it, and both are the same type.
	gs.Provide(func() StarterEcho.Server { return appServer{} }).Name("api")
	gs.Provide(func() StarterEcho.Server { return appServer{} }).Name("admin")
}

// appServer builds both instances: the standard assembly from the bundled
// NewInstance, then the application's routes and middleware — the
// same on every server, because the instance name is opaque to a server.
type appServer struct{}

func (appServer) Build(ctx context.Context, name string, config StarterEcho.Config, runtime *inbound.Runtime) (*StarterEcho.Instance, error) {
	s, err := StarterEcho.NewInstance(config)
	if err != nil {
		return nil, err
	}
	s.Echo.Use(func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			c.Response().Header().Set("X-App", "go-spring")
			return next(c)
		}
	})
	s.Echo.GET("/echo/:name", func(c echo.Context) error {
		return c.JSON(http.StatusOK, map[string]string{"message": "Hello, " + c.Param("name")})
	})
	s.Echo.GET("/greet", func(c echo.Context) error {
		return c.JSON(http.StatusOK, map[string]string{"message": "Hi, " + c.QueryParam("name")})
	})
	return s, nil
}

func main() {
	smoke.Main(func() {
		smoke.WaitReady(apiBase, 5*time.Second)
		runTest()
	}, "curl http://127.0.0.1:8023/echo/echo ; curl http://127.0.0.1:8024/greet?name=world")
}

const (
	apiBase   = "http://127.0.0.1:8023"
	adminBase = "http://127.0.0.1:8024"
)

// runTest walks both instances' routes; a wrong answer exits non-zero.
func runTest() {
	// Both instances get the same checks: one Server built them, so the routes
	// and the middleware are the same on either, and only the port (the one
	// thing Config says differently) differs.
	for _, base := range []string{apiBase, adminBase} {
		smoke.Get(base+"/echo/echo").
			AssertStatus(http.StatusOK).
			AssertHeader("X-App", "go-spring").
			AssertBody(`{"message":"Hello, echo"}`)
		smoke.Get(base+"/greet?name=world").
			AssertStatus(http.StatusOK).
			AssertHeader("X-App", "go-spring").
			AssertBody(`{"message":"Hi, world"}`)
	}

	// The marker check.sh greps: a green exit alone would also cover a process
	// that shut down before the assertions ran.
	fmt.Println("SMOKE OK")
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
