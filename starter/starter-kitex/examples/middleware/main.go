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
// application contributes a RegisterFunc (the service) and an OptionsFunc (the
// server middleware and the TTHeader meta handler), while the client supplies
// its own middleware. Both extension points are bean constructors, so the
// Greeter bean they are handed is injected by Go-Spring.
//
// The app self-asserts real Kitex calls and exits non-zero on failure.
package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"time"

	"github.com/cloudwego/kitex/client"
	"github.com/cloudwego/kitex/pkg/endpoint"
	"github.com/cloudwego/kitex/pkg/kerrors"
	"github.com/cloudwego/kitex/pkg/transmeta"
	"github.com/cloudwego/kitex/server"
	"github.com/cloudwego/kitex/transport"
	"go-spring.org/spring/gs"
	StarterKitex "go-spring.org/starter-kitex"
	echo "go-spring.org/starter-kitex/examples/middleware/kitex_gen/echo"
	"go-spring.org/starter-kitex/examples/middleware/kitex_gen/echo/echoservice"
)

// bizCode is the business error code the handler returns for the "fail"
// request; the client reads it back with kerrors.FromBizStatusError.
const bizCode int32 = 12001

func init() {
	// The Greeter is a bean, injected into the RegisterFunc constructor and
	// into the handler that function registers. This is the point of the
	// extension points being bean constructors rather than global functions.
	gs.Provide(func() *Greeter { return &Greeter{Word: "Hello"} }).Name("greeter")
	gs.Provide(func(g *Greeter) StarterKitex.RegisterFunc {
		return func(_ string, s server.Server) error {
			return echoservice.RegisterService(s, &EchoServiceImpl{greeter: g})
		}
	}).Caller(1)
	// The native options the starter appends after Config.ServerOptions.
	gs.Provide(func() StarterKitex.OptionsFunc {
		return func(StarterKitex.Config) ([]server.Option, error) {
			// The TTHeader handler is what carries a business error code on the
			// wire; Kitex does not install it by default.
			return []server.Option{
				server.WithMiddleware(countingServerMW),
				server.WithMetaHandler(transmeta.ServerTTHeaderHandler),
			}, nil
		}
	}).Caller(1)
}

// Greeter is the injected dependency: the word it carries proves the bean
// reached both the RegisterFunc constructor and the handler.
type Greeter struct {
	Word string
}

// Greet returns the configured word followed by the request text.
func (g *Greeter) Greet(msg string) string { return g.Word + ", " + msg }

// serverMW and clientMW count the native middlewares' invocations. Both sides
// run in this process, so an atomic counter is enough to prove each ran.
var (
	serverMW atomic.Int64
	clientMW atomic.Int64
)

// countingServerMW is a server-side unary middleware passed through
// server.WithMiddleware. It runs around every handler call.
func countingServerMW(next endpoint.Endpoint) endpoint.Endpoint {
	return func(ctx context.Context, req, resp any) error {
		serverMW.Add(1)
		return next(ctx, req, resp)
	}
}

// countingClientMW is a client-side unary middleware passed through
// client.WithMiddleware. It runs around every call the client makes.
func countingClientMW(next endpoint.Endpoint) endpoint.Endpoint {
	return func(ctx context.Context, req, resp any) error {
		clientMW.Add(1)
		return next(ctx, req, resp)
	}
}

// EchoServiceImpl implements the thrift-generated EchoService.
type EchoServiceImpl struct {
	greeter *Greeter
}

// Echo echoes the greeting built from the injected Greeter. The "fail"
// message takes the business-error path instead: kerrors.NewBizStatusError
// carries a code the client recognizes as a business failure rather than a
// transport failure.
func (s *EchoServiceImpl) Echo(ctx context.Context, req *echo.EchoRequest) (*echo.EchoResponse, error) {
	if req.Message == "fail" {
		return nil, kerrors.NewBizStatusError(bizCode, "echo refused")
	}
	return &echo.EchoResponse{Message: s.greeter.Greet(req.Message)}, nil
}

func main() {
	gs.RunSmoke(func() {
		runTest()
		fmt.Println("SMOKE OK")
	}, "The server listens on :8889; follow the README commands in another terminal.")
}

// runTest self-asserts the server, both middlewares, the business error and
// the graceful stop, then exits non-zero on the first failed assertion.
func runTest() {
	ctx := context.Background()
	greeter := &Greeter{Word: "Hello"}

	cli, err := echoservice.NewClient("echo-middleware",
		client.WithHostPorts("127.0.0.1:8889"),
		client.WithMiddleware(countingClientMW),
		// TTHeader on both sides is what lets the client read a business
		// error; without it the code would not travel back.
		client.WithTransportProtocol(transport.TTHeader),
		client.WithMetaHandler(transmeta.ClientTTHeaderHandler),
	)
	if err != nil {
		fail("create client: %v", err)
	}

	// ---- the server: one service, one server middleware ----
	resp, err := call(ctx, cli, "Go-Spring")
	if err != nil {
		fail("call Echo: %v", err)
	}
	if want := greeter.Greet("Go-Spring"); resp.Message != want {
		fail("echo: got %q want %q", resp.Message, want)
	}
	fmt.Println("server echoed:", resp.Message)

	if got := clientMW.Load(); got == 0 {
		fail("client middleware did not run")
	}
	if got := serverMW.Load(); got == 0 {
		fail("server middleware did not run")
	}
	fmt.Printf("middlewares ran: client=%d server=%d\n", clientMW.Load(), serverMW.Load())

	// ---- business error path ----
	_, err = cli.Echo(ctx, &echo.EchoRequest{Message: "fail"})
	bizErr, ok := kerrors.FromBizStatusError(err)
	if !ok {
		fail("business error: got %v, want a BizStatusError", err)
	}
	if bizErr.BizStatusCode() != bizCode {
		fail("business error: got code %d want %d", bizErr.BizStatusCode(), bizCode)
	}
	fmt.Println("business error code:", bizErr.BizStatusCode())
}

// call retries until the server is listening; Kitex binds inside Run, so the
// first call can race the readiness signal.
func call(ctx context.Context, cli echoservice.Client, msg string) (*echo.EchoResponse, error) {
	deadline := time.Now().Add(5 * time.Second)
	for {
		resp, err := cli.Echo(ctx, &echo.EchoRequest{Message: msg})
		if err == nil || time.Now().After(deadline) {
			return resp, err
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "FAIL: "+format+"\n", args...)
	os.Exit(1)
}

// init sets the working directory of the application to the directory
// where this source file resides.
// This ensures that any relative file operations are based on the source file location,
// not the process launch path.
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
