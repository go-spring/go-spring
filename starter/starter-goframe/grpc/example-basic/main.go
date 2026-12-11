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

// Command example is the goframe/grpc example: two configured instances, each
// assembled through the Driver bean its ${driver} key names. The starter
// registers nothing, so the driver registers what the example serves.
//
// apiDriver REPLACEs the standard assembly to add a native unary interceptor;
// adminDriver ADDs to DefaultDriver. Both are beans, so the prefix and tag
// they serve are injected.
package main

import (
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/gogf/gf/contrib/rpc/grpcx/v2"
	"go-spring.org/spring/gs"
	StarterGoFrameGRPC "go-spring.org/starter-goframe/grpc"
	"go-spring.org/starter-goframe/grpc/example-basic/idl/echo"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

func init() {
	// Each Driver is built with one injected settings bean, so the two
	// instances answer differently and the test can prove the ${driver} key
	// selected the right bean for each entry.
	gs.Provide(func() *driverConfig { return &driverConfig{tag: "api", prefix: ""} }).Name("apiConfig").Caller(1)
	gs.Provide(func() *driverConfig { return &driverConfig{tag: "admin", prefix: "admin:"} }).Name("adminConfig").Caller(1)
	gs.Provide(func(c *driverConfig) StarterGoFrameGRPC.Driver { return apiDriver{cfg: c} },
		gs.IndexArg(0, gs.TagArg("apiConfig"))).Name("apiDriver").Caller(1)
	gs.Provide(func(c *driverConfig) StarterGoFrameGRPC.Driver { return adminDriver{cfg: c} },
		gs.IndexArg(0, gs.TagArg("adminConfig"))).Name("adminDriver").Caller(1)
}

// driverConfig is the injected bean: the tag the api interceptor reports and
// the prefix the service prepends to every echo.
type driverConfig struct {
	tag    string
	prefix string
}

// apiDriver REPLACEs the standard assembly: it starts from the entry's
// GrpcServerConfig, adds a native unary interceptor, builds the server itself
// and registers the service.
type apiDriver struct {
	cfg *driverConfig
}

func (d apiDriver) CreateServer(ctx context.Context, name string, c StarterGoFrameGRPC.Config) (*StarterGoFrameGRPC.Server, error) {
	cfg := c.GrpcServerConfig()
	cfg.Options = append(cfg.Options, grpc.ChainUnaryInterceptor(tagInterceptor(d.cfg.tag)))
	svr := grpcx.Server.New(cfg)
	echo.RegisterEchoServiceServer(svr.Server, &echoService{prefix: d.cfg.prefix})
	return StarterGoFrameGRPC.NewServer(svr), nil
}

// adminDriver ADDs to the standard assembly: it takes DefaultDriver's server
// and registers the service on it.
type adminDriver struct {
	StarterGoFrameGRPC.DefaultDriver
	cfg *driverConfig
}

func (d adminDriver) CreateServer(ctx context.Context, name string, c StarterGoFrameGRPC.Config) (*StarterGoFrameGRPC.Server, error) {
	svr, err := d.DefaultDriver.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	echo.RegisterEchoServiceServer(svr.GRPC(), &echoService{prefix: d.cfg.prefix})
	return svr, nil
}

// tagInterceptor sets a response header, so the client can prove it ran.
func tagInterceptor(tag string) grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
		_ = grpc.SetHeader(ctx, metadata.Pairs("x-server-tag", tag))
		return handler(ctx, req)
	}
}

// echoService implements the EchoService gRPC interface defined in
// idl/echo.proto. Echo returns the request message with the instance's prefix;
// the reserved message "fail" exercises the business error path.
type echoService struct {
	echo.UnimplementedEchoServiceServer
	prefix string
}

func (s *echoService) Echo(ctx context.Context, req *echo.EchoRequest) (*echo.EchoResponse, error) {
	if req.Message == "fail" {
		return nil, status.Error(codes.InvalidArgument, "echo refused")
	}
	return &echo.EchoResponse{Message: s.prefix + req.Message}, nil
}

const (
	apiAddr   = "127.0.0.1:8001"
	adminAddr = "127.0.0.1:8011"
)

func main() {
	gs.RunSmoke(func() {
		time.Sleep(500 * time.Millisecond)
		runTest()
	}, "grpcurl -plaintext -d '{\"message\":\"hello\"}' localhost:8001 echo.EchoService/Echo")

	// RunSmoke returns after the container has shut down. The listeners must
	// be gone by then, not just the goroutines.
	assertPortClosed(apiAddr)
	assertPortClosed(adminAddr)
	fmt.Println("both listeners are closed after shutdown")
}

// runTest calls both instances; fail exits non-zero.
func runTest() {
	// api: REPLACE shape, native interceptor, injected settings.
	api := newClient(apiAddr)
	defer api.Close()
	header := metadata.MD{}
	resp, err := echo.NewEchoServiceClient(api).Echo(context.Background(),
		&echo.EchoRequest{Message: "hello"}, grpc.Header(&header))
	if err != nil {
		fail("api echo: %v", err)
	}
	if resp.Message != "hello" {
		fail("api echo: got %q want %q", resp.Message, "hello")
	}
	assertHeader(header, "x-server-tag", "api")

	// business error: the handler's status reaches the caller unchanged.
	_, err = echo.NewEchoServiceClient(api).Echo(context.Background(), &echo.EchoRequest{Message: "fail"})
	st, ok := status.FromError(err)
	if !ok || st.Code() != codes.InvalidArgument || st.Message() != "echo refused" {
		fail("business error: got %v, want InvalidArgument/echo refused", err)
	}
	fmt.Println("business error:", st.Code(), st.Message())

	// admin: ADD shape, different driver/addr/name, injected prefix.
	admin := newClient(adminAddr)
	defer admin.Close()
	resp, err = echo.NewEchoServiceClient(admin).Echo(context.Background(), &echo.EchoRequest{Message: "hello"})
	if err != nil {
		fail("admin echo: %v", err)
	}
	if resp.Message != "admin:hello" {
		fail("admin echo: got %q want %q", resp.Message, "admin:hello")
	}
	fmt.Println("admin echo:", resp.Message)
}

// newClient dials addr, retrying until the asynchronously bound listener
// answers: a "connection refused" right after startup is not a failure.
func newClient(addr string) *grpc.ClientConn {
	conn, err := grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		fail("dial %s: %v", addr, err)
	}
	for start := time.Now(); ; {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		_, err = echo.NewEchoServiceClient(conn).Echo(ctx, &echo.EchoRequest{Message: "probe"})
		cancel()
		if err == nil || time.Since(start) > 5*time.Second {
			if err != nil {
				fail("dial %s never answered: %v", addr, err)
			}
			return conn
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func assertHeader(md metadata.MD, key, want string) {
	if got := md.Get(key); len(got) == 0 || got[0] != want {
		fail("header %s: got %v want %q", key, got, want)
	}
}

// assertPortClosed fails unless dialing addr is refused.
func assertPortClosed(addr string) {
	conn, err := net.DialTimeout("tcp", addr, time.Second)
	if err == nil {
		_ = conn.Close()
		fail("%s still accepts connections after shutdown", addr)
	}
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "FAIL: "+format+"\n", args...)
	os.Exit(1)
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
