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
	"net/http"

	"github.com/cloudwego/hertz/pkg/app"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/cloud/smoke"
	"go-spring.org/spring/gs"
	StarterHertz "go-spring.org/starter-hertz"
)

func init() {
	// One server type, two beans: each entry needs a Server bean named
	// after it, and both are the same type.
	gs.Provide(func() StarterHertz.Server { return appServer{} }).Name("api")
	gs.Provide(func() StarterHertz.Server { return appServer{} }).Name("admin")
}

// appServer builds both instances: the standard assembly from the bundled
// NewInstance, then the application's routes and middleware — the
// same on every server, because the instance name is opaque to a server.
type appServer struct{}

func (appServer) Build(ctx context.Context, name string, config StarterHertz.Config, runtime *inbound.Runtime) (*StarterHertz.Instance, error) {
	s, err := StarterHertz.NewInstance(config)
	if err != nil {
		return nil, err
	}
	s.Hertz.Use(func(ctx context.Context, c *app.RequestContext) {
		c.Header("X-App", "go-spring")
		c.Next(ctx)
	})
	s.Hertz.GET("/echo/:name", func(_ context.Context, c *app.RequestContext) {
		c.JSON(http.StatusOK, map[string]string{"message": "Hello, " + c.Param("name")})
	})
	s.Hertz.GET("/greet", func(_ context.Context, c *app.RequestContext) {
		c.JSON(http.StatusOK, map[string]string{"message": "Hi, " + c.Query("name")})
	})
	return s, nil
}

func main() {
	smoke.Run(runTest, "curl http://127.0.0.1:8052/echo/hertz ; curl http://127.0.0.1:8053/greet?name=world")
}

// runTest walks both instances' routes; fail exits non-zero.
//
// It is given the addresses spring.hertz.api and spring.hertz.admin listen
// on.
func runTest(ctx context.Context, ts *struct {
	APIAddr   string `value:"${spring.hertz.api.addr}"`
	AdminAddr string `value:"${spring.hertz.admin.addr}"`
}) {
	// Both instances get the same checks: one Server built them, so the routes
	// and the middleware are the same on either, and only the port (the one
	// thing Config says differently) differs.
	for _, base := range []string{"http://" + ts.APIAddr, "http://" + ts.AdminAddr} {
		smoke.Get(base+"/echo/hertz").AssertStatus(http.StatusOK).
			AssertHeader("X-App", "go-spring").
			AssertBody(`{"message":"Hello, hertz"}`)
		smoke.Get(base+"/greet?name=world").AssertStatus(http.StatusOK).
			AssertHeader("X-App", "go-spring").
			AssertBody(`{"message":"Hi, world"}`)
	}
}
