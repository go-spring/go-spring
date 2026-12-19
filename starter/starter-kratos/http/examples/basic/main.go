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

// Command example is the basic kratos HTTP example: one configured server and
// one Server bean that mounts a route through the native kratos Router. The
// handler bean is injected, so the bean graph reaches the native server through
// the starter. The app self-asserts with a real HTTP client.
package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/go-kratos/kratos/v2/errors"
	khttp "github.com/go-kratos/kratos/v2/transport/http"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/smoke"
	StarterKratosHTTP "go-spring.org/starter-kratos/http"
)

const addr = "127.0.0.1:18201"

func init() {
	// One bean, one instance: the bean carries the entry's name (spring.kratos-http.api).
	gs.Provide(func() *Greeter { return &Greeter{prefix: "Hello"} })
	gs.Provide(func(g *Greeter) StarterKratosHTTP.Server { return &apiServer{g} }).Name("api")
}

// apiServer mounts this example's routes on a server built by NewInstance.
type apiServer struct {
	g *Greeter
}

func (d *apiServer) Build(ctx context.Context, _ string, config StarterKratosHTTP.Config, _ *inbound.Runtime) (*StarterKratosHTTP.Instance, error) {
	s, err := StarterKratosHTTP.NewInstance(config)
	if err != nil {
		return nil, err
	}
	s.HTTP.Route("/").GET("/greet", func(ctx khttp.Context) error {
		who := ctx.Query().Get("name")
		if who == "" {
			return errors.BadRequest("INVALID_ARGUMENT", "name is required")
		}
		return ctx.String(http.StatusOK, d.g.greet(who))
	})
	return s, nil
}

// Greeter is the bean the Server injects.
type Greeter struct{ prefix string }

func (g *Greeter) greet(name string) string { return g.prefix + ", " + name }

func main() {
	smoke.Main(func() {
		runTest()
	}, "curl 'http://127.0.0.1:18201/greet?name=world'")
}

func runTest() {
	smoke.WaitReady("http://"+addr, 8*time.Second)

	resp := smoke.Get("http://" + addr + "/greet?name=world").
		AssertStatus(http.StatusOK).
		AssertBody("Hello, world")
	fmt.Println("greeting:", resp.Body)

	// A business error is a native kratos error: the server's default error
	// encoder turns it into the documented JSON shape and status.
	smoke.Get("http://" + addr + "/greet").AssertStatus(http.StatusBadRequest)
	fmt.Println("missing name arrived as 400")

	fmt.Println("SMOKE OK")
}

func init() {
	_, filename, _, ok := runtime.Caller(0)
	if ok {
		if err := os.Chdir(filepath.Dir(filename)); err != nil {
			panic(err)
		}
	}
}
