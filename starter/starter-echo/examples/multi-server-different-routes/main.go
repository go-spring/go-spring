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

	"github.com/labstack/echo/v4"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/cloud/smoke"
	"go-spring.org/spring/gs"
	StarterEcho "go-spring.org/starter-echo"
)

func init() {
	// Two Server beans (main.go), each owning one instance's assembly:
	// the bean named api serves spring.echo.api, the one named admin serves
	// spring.echo.admin.
	gs.Provide(func() StarterEcho.Server { return apiServer{} }).Name("api")
	gs.Provide(func() StarterEcho.Server { return adminServer{} }).Name("admin")
}

type apiServer struct{}

func (apiServer) Build(ctx context.Context, name string, config StarterEcho.Config, runtime *inbound.Runtime) (*StarterEcho.Instance, error) {
	s, err := StarterEcho.NewInstance(config)
	if err != nil {
		return nil, err
	}
	s.Echo.GET("/whoami", func(c echo.Context) error { return c.String(http.StatusOK, "api") })
	return s, nil
}

type adminServer struct{}

func (adminServer) Build(ctx context.Context, name string, config StarterEcho.Config, runtime *inbound.Runtime) (*StarterEcho.Instance, error) {
	s, err := StarterEcho.NewInstance(config)
	if err != nil {
		return nil, err
	}
	s.Echo.GET("/whoami", func(c echo.Context) error { return c.String(http.StatusOK, "admin") })
	return s, nil
}

func main() {
	smoke.Run(runTest, "curl http://127.0.0.1:18003/whoami ; curl http://127.0.0.1:18004/whoami")
}

// runTest proves each instance was built by its OWN Server bean; a wrong
// answer exits non-zero.
//
// It is given the addresses spring.echo.api and spring.echo.admin listen
// on.
func runTest(ctx context.Context, ts *struct {
	APIAddr   string `value:"${spring.echo.api.addr}"`
	AdminAddr string `value:"${spring.echo.admin.addr}"`
}) {
	assertWhoami("http://"+ts.APIAddr+"/whoami", "api")
	assertWhoami("http://"+ts.AdminAddr+"/whoami", "admin")
}

// assertWhoami fails unless url answers want: the Server bean named after the
// entry built that instance, so a server can only answer with its own name.
func assertWhoami(url, want string) {
	smoke.Get(url).AssertStatus(http.StatusOK).AssertBody(want)
	fmt.Printf("%s -> %s\n", url, want)
}
