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

// Command example is the simplest starter-echo example: one configured
// instance, one Server bean, two routes. The starter owns the listener;
// the bean builds the engine with NewInstance and mounts the routes on it. The app self-asserts
// both routes and exits non-zero on failure.
package main

import (
	"context"
	"net/http"

	"github.com/labstack/echo/v4"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/cloud/smoke"
	"go-spring.org/spring/gs"
	StarterEcho "go-spring.org/starter-echo"
)

func init() {
	// One bean, one instance: the bean carries the entry's name (spring.echo.api).
	gs.Provide(func() StarterEcho.Server { return apiServer{} }).Name("api")
}

// apiServer mounts this example's routes on a server built by NewInstance.
type apiServer struct{}

func (apiServer) Build(ctx context.Context, name string, config StarterEcho.Config,
	runtime *inbound.Runtime) (*StarterEcho.Instance, error) {
	s, err := StarterEcho.NewInstance(config)
	if err != nil {
		return nil, err
	}
	s.Echo.GET("/ping", func(c echo.Context) error {
		return c.String(http.StatusOK, "pong")
	})
	s.Echo.GET("/echo/:name", func(c echo.Context) error {
		return c.JSON(http.StatusOK, map[string]string{"message": "Hello, " + c.Param("name")})
	})
	return s, nil
}

func main() {
	smoke.Run(runTest)
}

// runTest walks the example's routes; a wrong answer exits non-zero.
//
// It is given the address spring.echo.api listens on.
func runTest(ctx context.Context, ts *struct {
	Addr string `value:"${spring.echo.api.addr}"`
}) {
	base := "http://" + ts.Addr

	smoke.Get(base + "/ping").
		AssertStatus(http.StatusOK).
		AssertBody("pong")

	smoke.Get(base + "/echo/echo").
		AssertStatus(http.StatusOK).
		AssertBody(`{"message":"Hello, echo"}`)
}
