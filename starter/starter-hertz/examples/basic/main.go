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

// Command example is starter-hertz's simplest example: one configured
// instance, one Server bean, two routes. It calls its own routes once
// up and exits non-zero on a wrong answer.
package main

import (
	"context"
	"net/http"

	"github.com/cloudwego/hertz/pkg/app"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/cloud/smoke"
	"go-spring.org/spring/gs"
	StarterHertz "go-spring.org/starter-hertz"
)

func init() {
	// One bean, one instance: the bean carries the entry's name (spring.hertz.api).
	gs.Provide(func() StarterHertz.Server { return apiServer{} }).Name("api")
}

// apiServer mounts this example's routes on a server built by NewInstance.
type apiServer struct{}

func (apiServer) Build(ctx context.Context, name string, config StarterHertz.Config,
	runtime *inbound.Runtime) (*StarterHertz.Instance, error) {
	srv, err := StarterHertz.NewInstance(config)
	if err != nil {
		return nil, err
	}
	srv.Hertz.GET("/ping", func(_ context.Context, c *app.RequestContext) {
		c.String(http.StatusOK, "pong")
	})
	srv.Hertz.GET("/echo/:name", func(_ context.Context, c *app.RequestContext) {
		c.JSON(http.StatusOK, map[string]string{"message": "Hello, " + c.Param("name")})
	})
	return srv, nil
}

func main() {
	smoke.Run(runTest, "curl http://127.0.0.1:8003/echo/hertz")
}

// runTest walks the example's routes; a wrong answer exits non-zero.
// runTest is given the address spring.hertz.api listens on.
func runTest(ctx context.Context, ts *struct {
	Addr string `value:"${spring.hertz.api.addr}"`
}) {
	base := "http://" + ts.Addr

	smoke.Get(base + "/ping").
		AssertStatus(http.StatusOK).
		AssertBody("pong")

	smoke.Get(base + "/echo/hertz").
		AssertStatus(http.StatusOK).
		AssertBody(`{"message":"Hello, hertz"}`)
}
