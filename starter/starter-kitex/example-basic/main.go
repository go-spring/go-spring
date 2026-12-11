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

// Command example is starter-kitex's example: two configured instances, each
// assembled through the Driver bean its ${driver} key names. The starter
// registers no service, so each driver registers the example's. The app
// self-asserts real Kitex calls and exits non-zero on failure.
//
// The two entries also demonstrate the two customization shapes documented on
// StarterKitex.Driver: "api" REPLACES the assembly (Config.ServerOptions plus
// a native middleware), "backup" ADDS to DefaultDriver. Both drivers are bean
// constructors, so the Greeter bean they are handed is injected by Go-Spring.
package main

import (
	"context"
	"fmt"
	"net"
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
	echo "go-spring.org/starter-kitex/example-basic/kitex_gen/echo"
	"go-spring.org/starter-kitex/example-basic/kitex_gen/echo/echoservice"
)

// bizCode is the business error code the handler returns for the "fail"
// request; the client reads it back with kerrors.FromBizStatusError.
const bizCode int32 = 12001

func init() {
	// The Greeter is a bean, injected into both Driver constructors and into
	// the handler the drivers register. This is the point of a Driver being a
	// container bean rather than a global function.
	gs.Provide(func() *Greeter { return &Greeter{Word: "Hello"} }).Name("greeter")
	gs.Provide(func(g *Greeter) StarterKitex.Driver {
		return replaceDriver{greeter: g}
	}).Name("kitexReplaceDriver").Caller(1)
	gs.Provide(func(g *Greeter) StarterKitex.Driver {
		return backupDriver{greeter: g}
	}).Name("kitexBackupDriver").Caller(1)
}

// Greeter is the injected dependency: the word it carries proves the bean
// reached both the driver and the handler.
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

// replaceDriver is the REPLACE shape: it starts from the configured options,
// appends a native server middleware, builds the server and registers the
// service on it.
type replaceDriver struct {
	greeter *Greeter
}

// CreateServer builds the "api" instance.
func (d replaceDriver) CreateServer(ctx context.Context, name string, c StarterKitex.Config) (*StarterKitex.Server, error) {
	opts, err := c.ServerOptions()
	if err != nil {
		return nil, err
	}
	// The TTHeader handler is what carries a business error code on the wire;
	// Kitex does not install it by default.
	opts = append(opts,
		server.WithMiddleware(countingServerMW),
		server.WithMetaHandler(transmeta.ServerTTHeaderHandler),
	)
	svr := server.NewServer(opts...)
	if err := echoservice.RegisterService(svr, &EchoServiceImpl{greeter: d.greeter}); err != nil {
		return nil, err
	}
	return StarterKitex.NewServer(c, svr), nil
}

// backupDriver is the ADD shape: it embeds DefaultDriver, then registers the
// service on the server the standard assembly built.
type backupDriver struct {
	StarterKitex.DefaultDriver
	greeter *Greeter
}

// CreateServer builds the "backup" instance.
func (d backupDriver) CreateServer(ctx context.Context, name string, c StarterKitex.Config) (*StarterKitex.Server, error) {
	svr, err := d.DefaultDriver.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	return svr, echoservice.RegisterService(svr.Kitex(), &EchoServiceImpl{greeter: d.greeter})
}

// readyNow is a gs.ReadySignal that fires immediately, for the standalone
// lifecycle probe below.
type readyNow struct{}

// TriggerAndWait implements gs.ReadySignal.
func (readyNow) TriggerAndWait() <-chan struct{} {
	ch := make(chan struct{})
	close(ch)
	return ch
}

func main() {
	gs.RunSmoke(runTest, "Both instances listen on :8888 and :8889; follow the README commands in another terminal.")
}

// runTest self-asserts both instances, the two middlewares, the business error
// and the graceful stop, then exits non-zero on the first failed assertion.
func runTest() {
	ctx := context.Background()
	greeter := &Greeter{Word: "Hello"}

	api, err := echoservice.NewClient("echo-api",
		client.WithHostPorts("127.0.0.1:8888"),
		client.WithMiddleware(countingClientMW),
		// TTHeader on both sides is what lets the client read a business
		// error; without it the code would not travel back.
		client.WithTransportProtocol(transport.TTHeader),
		client.WithMetaHandler(transmeta.ClientTTHeaderHandler),
	)
	if err != nil {
		fail("create api client: %v", err)
	}
	backup, err := echoservice.NewClient("echo-backup", client.WithHostPorts("127.0.0.1:8889"))
	if err != nil {
		fail("create backup client: %v", err)
	}

	// ---- instance "api": REPLACE driver with a server middleware ----
	resp, err := call(ctx, api, "Go-Spring")
	if err != nil {
		fail("call api Echo: %v", err)
	}
	if want := "Hello, Go-Spring"; resp.Message != want {
		fail("api echo: got %q want %q", resp.Message, want)
	}
	fmt.Println("api instance echoed:", resp.Message)

	if got := clientMW.Load(); got == 0 {
		fail("client middleware did not run")
	}
	if got := serverMW.Load(); got == 0 {
		fail("server middleware did not run")
	}
	fmt.Printf("middlewares ran: client=%d server=%d\n", clientMW.Load(), serverMW.Load())

	// ---- instance "backup": ADD driver, a distinct addr and name ----
	resp, err = call(ctx, backup, "backup")
	if err != nil {
		fail("call backup Echo: %v", err)
	}
	if want := greeter.Greet("backup"); resp.Message != want {
		fail("backup echo: got %q want %q", resp.Message, want)
	}
	fmt.Println("backup instance echoed:", resp.Message)

	// ---- business error path ----
	_, err = api.Echo(ctx, &echo.EchoRequest{Message: "fail"})
	bizErr, ok := kerrors.FromBizStatusError(err)
	if !ok {
		fail("business error: got %v, want a BizStatusError", err)
	}
	if bizErr.BizStatusCode() != bizCode {
		fail("business error: got code %d want %d", bizErr.BizStatusCode(), bizCode)
	}
	fmt.Println("business error code:", bizErr.BizStatusCode())

	// ---- graceful stop: the same Server.Run/Stop path, on a spare port ----
	checkGracefulStop(greeter)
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

// checkGracefulStop runs a standalone server on an ephemeral port, proves it
// serves, stops it through StarterKitex.Server.Stop, and proves the port stops
// accepting connections. It exercises the same lifecycle the container uses
// without disturbing the Go-Spring-managed instances above.
func checkGracefulStop(greeter *Greeter) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		fail("probe listen: %v", err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()

	cfg := StarterKitex.Config{
		Addr:                      addr,
		Name:                      "echo-probe",
		CompatibleUnaryMiddleware: true,
	}
	opts, err := cfg.ServerOptions()
	if err != nil {
		fail("probe options: %v", err)
	}
	s := server.NewServer(opts...)
	if err := echoservice.RegisterService(s, &EchoServiceImpl{greeter: greeter}); err != nil {
		fail("probe register: %v", err)
	}
	svr := StarterKitex.NewServer(cfg, s)

	done := make(chan error, 1)
	go func() { done <- svr.Run(context.Background(), readyNow{}) }()

	cli, err := echoservice.NewClient("echo-probe", client.WithHostPorts(addr))
	if err != nil {
		fail("probe client: %v", err)
	}
	if _, err := call(context.Background(), cli, "probe"); err != nil {
		fail("probe call: %v", err)
	}

	if err := svr.Stop(context.Background()); err != nil {
		fail("probe stop: %v", err)
	}
	select {
	case err := <-done:
		if err != nil {
			fail("probe Run: %v", err)
		}
	case <-time.After(5 * time.Second):
		fail("probe server did not stop")
	}

	// The listener is closed by Stop; a dial must now be refused.
	deadline := time.Now().Add(3 * time.Second)
	for {
		conn, err := net.DialTimeout("tcp", addr, 100*time.Millisecond)
		if err != nil {
			break
		}
		_ = conn.Close()
		if time.Now().After(deadline) {
			fail("probe: %s still accepts connections after Stop", addr)
		}
		time.Sleep(20 * time.Millisecond)
	}
	fmt.Printf("graceful stop: %s no longer accepts connections\n", addr)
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
