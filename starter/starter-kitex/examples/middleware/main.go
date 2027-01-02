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

// Command examples/middleware shows Kitex's native middleware on both sides of
// a call. The starter registers no service and installs no middleware: the
// application contributes one Server bean that registers the service and
// passes the server middlewares to NewInstance, while the client supplies its
// own. The example asserts the order the middlewares run in, that one of them
// hands the handler a value through the context, and that one of them answers
// a request without the handler.
//
// The app self-asserts and exits non-zero on failure.
package main

import (
	"context"
	"fmt"
	"sync"

	"github.com/cloudwego/kitex/client"
	"github.com/cloudwego/kitex/pkg/endpoint"
	"github.com/cloudwego/kitex/server"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/cloud/smoke"
	"go-spring.org/spring/gs"
	StarterKitex "go-spring.org/starter-kitex"
	echo "go-spring.org/starter-kitex/examples/middleware/kitex_gen/echo"
	"go-spring.org/starter-kitex/examples/middleware/kitex_gen/echo/echoservice"
	"go-spring.org/stdlib/errutil"
)

// name is the service name the client dials.
const name = "echo-middleware"

func init() {
	gs.Provide(func() *apiServer { return &apiServer{} }).Name("kitex").As[StarterKitex.Server]()
}

// apiServer registers this example's service on a server built by NewInstance,
// and records what ran around each call: the middlewares and the handler all
// note themselves on its trace.
type apiServer struct {
	// trace lists, in order, what ran around a call. Each middleware notes
	// itself on the way in with "name >" and on the way out with "name <".
	mu    sync.Mutex
	trace []string
}

// Build passes the server middlewares to NewInstance, which appends them
// after the configured options. They wrap the handler in the order given:
// loggingMW is the outermost, blockMW sits next to the handler.
func (s *apiServer) Build(ctx context.Context, name string, config StarterKitex.Config, _ *inbound.Runtime) (*StarterKitex.Instance, error) {
	instance, err := StarterKitex.NewInstance(config,
		server.WithMiddleware(s.loggingMW),
		server.WithMiddleware(s.requestIDMW),
		server.WithMiddleware(s.blockMW),
	)
	if err != nil {
		return nil, err
	}
	return instance, echoservice.RegisterService(instance.Server, &EchoServiceImpl{api: s})
}

func (s *apiServer) mark(step string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.trace = append(s.trace, step)
}

// loggingMW is the outermost server middleware. It sees every call before and
// after the handler, which is where access logging and timing go.
func (s *apiServer) loggingMW(next endpoint.Endpoint) endpoint.Endpoint {
	return func(ctx context.Context, req, resp any) error {
		s.mark("logging >")
		err := next(ctx, req, resp)
		s.mark("logging <")
		return err
	}
}

// requestIDKey is the context key requestIDMW sets.
type requestIDKey struct{}

// requestIDMW puts a value into the context, and the handler reads it back.
func (s *apiServer) requestIDMW(next endpoint.Endpoint) endpoint.Endpoint {
	return func(ctx context.Context, req, resp any) error {
		s.mark("requestID >")
		err := next(context.WithValue(ctx, requestIDKey{}, "req-42"), req, resp)
		s.mark("requestID <")
		return err
	}
}

// blockMW answers one request itself and never calls the handler. A thrift
// method's request is its generated args struct, and the declared parameter
// is a field on it.
func (s *apiServer) blockMW(next endpoint.Endpoint) endpoint.Endpoint {
	return func(ctx context.Context, req, resp any) error {
		s.mark("block >")
		if args, ok := req.(*echo.EchoServiceEchoArgs); ok && args.Req.Message == "blocked" {
			s.mark("block !")
			return errutil.Explain(nil, "blocked by middleware")
		}
		err := next(ctx, req, resp)
		s.mark("block <")
		return err
	}
}

// clientMW is a client-side middleware. It wraps the call on the caller's
// side, so it runs outside everything the server does.
func (s *apiServer) clientMW(next endpoint.Endpoint) endpoint.Endpoint {
	return func(ctx context.Context, req, resp any) error {
		s.mark("client >")
		err := next(ctx, req, resp)
		s.mark("client <")
		return err
	}
}

// EchoServiceImpl implements the thrift-generated EchoService. api is the
// server it notes its own step on.
type EchoServiceImpl struct {
	api *apiServer
}

// Echo returns the request message prefixed with the request id, which came
// from requestIDMW through the context.
func (s *EchoServiceImpl) Echo(ctx context.Context, req *echo.EchoRequest) (*echo.EchoResponse, error) {
	s.api.mark("handler")
	id, _ := ctx.Value(requestIDKey{}).(string)
	return &echo.EchoResponse{Message: id + ": " + req.Message}, nil
}

func main() {
	smoke.Run(runTest)
}

// runTest self-asserts the order the middlewares run in, the value one of
// them hands the handler, and the request one of them blocks, then exits
// non-zero on the first failed assertion.
//
// It is given the address spring.kitex listens on and the server that holds
// the recorded trace.
func runTest(ctx context.Context, ts *struct {
	Addr string     `value:"${spring.kitex.addr}"`
	API  *apiServer `autowire:"kitex"`
}) {
	cli, err := echoservice.NewClient(name,
		client.WithHostPorts(ts.Addr),
		client.WithMiddleware(ts.API.clientMW),
	)
	if err != nil {
		smoke.Fail("create client: %v", err)
	}

	// 1. Order. On the server the middleware given first is the outermost and
	// the handler is innermost; each runs again on the way out. The client
	// middleware wraps all of it. Nothing has run yet, so the trace is empty.
	resp, err := cli.Echo(ctx, &echo.EchoRequest{Message: "Go-Spring"})
	if err != nil {
		smoke.Fail("call Echo: %v", err)
	}
	ts.API.assertTrace("client >", "logging >", "requestID >", "block >", "handler",
		"block <", "requestID <", "logging <", "client <")

	// 2. What a middleware puts into the context reaches the handler.
	if want := "req-42: Go-Spring"; resp.Message != want {
		smoke.Fail("echo: got %q want %q", resp.Message, want)
	}
	fmt.Println("response:", resp.Message)

	// 3. A middleware can answer without the handler.
	ts.API.resetTrace()
	if _, err := cli.Echo(ctx, &echo.EchoRequest{Message: "blocked"}); err == nil {
		smoke.Fail("blocked request: got no error")
	}
	ts.API.assertTrace("client >", "logging >", "requestID >", "block >", "block !",
		"requestID <", "logging <", "client <")
}

func (s *apiServer) resetTrace() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.trace = nil
}

// assertTrace fails unless the recorded steps are exactly want, in order.
func (s *apiServer) assertTrace(want ...string) {
	s.mu.Lock()
	got := fmt.Sprint(s.trace)
	s.mu.Unlock()
	if got != fmt.Sprint(want) {
		smoke.Fail("order: got %s want %s", got, fmt.Sprint(want))
	}
	fmt.Println("order:", got)
}
