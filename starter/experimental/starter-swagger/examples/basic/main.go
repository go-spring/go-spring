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

package main

import (
	"context"
	"net/http"
	"strings"

	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/cloud/smoke"
	"go-spring.org/spring/gs"
	StarterHTTPServer "go-spring.org/starter-http-server"
	StarterSwagger "go-spring.org/starter-swagger"
)

func init() {
	// The swagger starter contributes the Swagger UI as an endpoint.Endpoint
	// (auto-mounted by the actuator) and as a concrete *StarterSwagger.UI. This
	// example does not run the actuator, so the net/http server's Server bean
	// mounts the UI's subtree on the mux itself.
	gs.Provide(func(ui *StarterSwagger.UI) StarterHTTPServer.Server { return &apiServer{ui} }).Name("api")
}

// apiServer is the net/http server's Server bean: the standard assembly, then
// the Swagger UI's subtree mounted on the mux.
type apiServer struct {
	ui *StarterSwagger.UI
}

func (d *apiServer) Build(ctx context.Context, name string, config StarterHTTPServer.Config, runtime *inbound.Runtime) (*StarterHTTPServer.Instance, error) {
	s, err := StarterHTTPServer.NewInstance(config)
	if err != nil {
		return nil, err
	}
	s.ServeMux.Handle(d.ui.Path(), d.ui)
	return s, nil
}

func main() {
	smoke.Run(runTest, "Follow the README commands in another terminal.")
}

func runTest(ctx context.Context, ts *struct {
	Addr string `value:"${spring.http.api.addr}"`
}) {
	base := "http://" + ts.Addr

	// Feature 1: the UI shell is served at the base path and references the
	// Swagger UI assets plus our own spec URL.
	page := smoke.Get(base + "/swagger/").AssertStatus(http.StatusOK).Body
	if !strings.Contains(page, "swagger-ui") || !strings.Contains(page, "openapi.json") {
		smoke.Fail("UI page missing expected markers: %q", page)
	}

	// Feature 2: index.html resolves to the same shell.
	if idx := smoke.Get(base + "/swagger/index.html").AssertStatus(http.StatusOK).Body; !strings.Contains(idx, "swagger-ui") {
		smoke.Fail("index.html missing UI markers: %q", idx)
	}

	// Feature 3: the generated OpenAPI document is served verbatim.
	spec := smoke.Get(base + "/swagger/openapi.json").AssertStatus(http.StatusOK).Body
	if !strings.Contains(spec, "\"openapi\"") || !strings.Contains(spec, "Greeter API") {
		smoke.Fail("spec missing expected content: %q", spec)
	}
}
