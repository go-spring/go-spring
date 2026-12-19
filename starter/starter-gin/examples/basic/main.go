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
	smoke.Main(func() {
		smoke.WaitReady(appBase, 5*time.Second)
		runTest()
	}, "curl http://127.0.0.1:8020/ping")
}

const appBase = "http://127.0.0.1:8020"

// runTest walks the example's routes; a wrong answer exits non-zero.
func runTest() {
	smoke.Get(appBase + "/ping").
		AssertStatus(http.StatusOK).
		AssertBody("pong")

	smoke.Get(appBase + "/echo/gin").
		AssertStatus(http.StatusOK).
		AssertBody(`{"message":"Hello, gin"}`)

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
