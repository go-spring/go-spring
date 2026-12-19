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
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/cloudwego/hertz/pkg/app"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/smoke"
	StarterHertz "go-spring.org/starter-hertz"
)

const appBase = "http://127.0.0.1:8003"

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
	smoke.Main(func() {
		smoke.WaitReady(appBase, 5*time.Second)
		runTest()
	}, "curl http://127.0.0.1:8003/echo/hertz")
}

// runTest walks the example's routes; a wrong answer exits non-zero.
func runTest() {
	smoke.Get(appBase + "/ping").
		AssertStatus(http.StatusOK).
		AssertBody("pong")

	smoke.Get(appBase + "/echo/hertz").
		AssertStatus(http.StatusOK).
		AssertBody(`{"message":"Hello, hertz"}`)

	// The marker check.sh greps: a green exit alone would also cover a process
	// that shut down before the assertions ran.
	fmt.Println("SMOKE OK")
}

// init changes into this file's directory, so conf/app.properties is found
// wherever the example is started from.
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
