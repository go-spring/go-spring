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

// Command example is starter-kitex's basic example: one server configured
// under ${spring.kitex}, serving one generated Echo service. The starter
// registers no service and installs no middleware, so the application
// contributes one Server bean that registers the service on the server the
// starter builds. Middlewares are the middleware example's subject.
//
// The app self-asserts a real Kitex call and exits non-zero on failure.
package main

import (
	"context"
	"fmt"

	"github.com/cloudwego/kitex/client"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/cloud/smoke"
	"go-spring.org/spring/gs"
	StarterKitex "go-spring.org/starter-kitex"
	echo "go-spring.org/starter-kitex/examples/basic/kitex_gen/echo"
	"go-spring.org/starter-kitex/examples/basic/kitex_gen/echo/echoservice"
)

// name is the service name the client dials.
const name = "echo-api"

func init() {
	gs.Provide(func() StarterKitex.Server { return apiServer{} }).Name("kitex")
}

// apiServer registers this example's service on a server built by NewInstance.
type apiServer struct{}

func (apiServer) Build(ctx context.Context, name string, config StarterKitex.Config, _ *inbound.Runtime) (*StarterKitex.Instance, error) {
	instance, err := StarterKitex.NewInstance(config)
	if err != nil {
		return nil, err
	}
	return instance, echoservice.RegisterService(instance.Server, &EchoServiceImpl{})
}

// EchoServiceImpl implements the thrift-generated EchoService.
type EchoServiceImpl struct{}

// Echo returns the request message unchanged, so the client has a
// deterministic value to assert on.
func (s *EchoServiceImpl) Echo(ctx context.Context, req *echo.EchoRequest) (*echo.EchoResponse, error) {
	return &echo.EchoResponse{Message: req.Message}, nil
}

func main() {
	smoke.Run(runTest, "The server listens on :8888; follow the README commands in another terminal.")
}

// runTest calls the server once and asserts the answer.
//
// It is given the address spring.kitex listens on.
func runTest(ctx context.Context, ts *struct {
	Addr string `value:"${spring.kitex.addr}"`
}) {
	cli, err := echoservice.NewClient(name, client.WithHostPorts(ts.Addr))
	if err != nil {
		smoke.Fail("create client: %v", err)
	}
	want := "Hello, Kitex!"
	resp, err := cli.Echo(ctx, &echo.EchoRequest{Message: want})
	if err != nil {
		smoke.Fail("call Echo: %v", err)
	}
	if resp.Message != want {
		smoke.Fail("echo: got %q want %q", resp.Message, want)
	}
	fmt.Println("response:", resp.Message)
}
