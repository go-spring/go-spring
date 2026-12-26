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

// Command example is the simplest starter-gin example: one configured
// instance, one Server bean, two routes. The starter owns the listener;
// the bean mounts the routes on the engine it is handed. The app self-asserts
// both routes and exits non-zero on failure.
package main

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/cloud/smoke"
	"go-spring.org/spring/gs"
	StarterGin "go-spring.org/starter-gin"
)

func init() {
	// One bean, one instance: the bean carries the entry's name (spring.gin.api).
	gs.Provide(func() StarterGin.Server { return apiServer{} }).Name("api")
}

// apiServer mounts this example's routes on a server built by NewInstance.
type apiServer struct{}

func (apiServer) Build(ctx context.Context, name string, config StarterGin.Config,
	runtime *inbound.Runtime) (*StarterGin.Instance, error) {
	s, err := StarterGin.NewInstance(config)
	if err != nil {
		return nil, err
	}
	s.Engine.GET("/ping", func(c *gin.Context) { c.String(http.StatusOK, "pong") })
	s.Engine.GET("/echo/:name", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"message": "Hello, " + c.Param("name")})
	})
	return s, nil
}

func main() {
	smoke.Run(runTest, "curl http://127.0.0.1:8020/ping")
}

// runTest walks the example's routes; a wrong answer exits non-zero.
//
// It is given the address spring.gin.api listens on.
func runTest(ctx context.Context, ts *struct {
	Addr string `value:"${spring.gin.api.addr}"`
}) {
	base := "http://" + ts.Addr

	smoke.Get(base + "/ping").
		AssertStatus(http.StatusOK).
		AssertBody("pong")

	smoke.Get(base + "/echo/gin").
		AssertStatus(http.StatusOK).
		AssertBody(`{"message":"Hello, gin"}`)
}
