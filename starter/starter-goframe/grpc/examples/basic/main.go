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

// Command example is the goframe/grpc example: two configured instances with
// different behavior, each built by the Server bean that carries its own
// name — the admin instance prefixes its echo, the api instance does not. A
// Server bean never branches on the instance name, so the difference is two
// beans.
package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/smoke"
	StarterGoFrameGRPC "go-spring.org/starter-goframe/grpc"
	"go-spring.org/starter-goframe/grpc/examples/basic/idl/echo"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
)

func init() {
	// Two Server beans, each owning one instance; a bean only ever serves
	// the entry it is named after.
	gs.Provide(func() StarterGoFrameGRPC.Server { return apiServer{} }).Name("api")
	gs.Provide(func() StarterGoFrameGRPC.Server { return adminServer{} }).Name("admin")
}

// apiServer registers this example's service on a server built by NewInstance.
type apiServer struct{}

func (apiServer) Build(ctx context.Context, name string, config StarterGoFrameGRPC.Config,
	runtime *inbound.Runtime) (*StarterGoFrameGRPC.Instance, error) {
	s, err := StarterGoFrameGRPC.NewInstance(config)
	if err != nil {
		return nil, err
	}
	echo.RegisterEchoServiceServer(s.GRPC, &echoService{prefix: ""})
	return s, nil
}

// adminServer is the admin entry's Server bean: the same assembly, with the
// service prefixed so a client can tell which entry answered.
type adminServer struct{}

func (adminServer) Build(ctx context.Context, name string, config StarterGoFrameGRPC.Config,
	runtime *inbound.Runtime) (*StarterGoFrameGRPC.Instance, error) {
	s, err := StarterGoFrameGRPC.NewInstance(config)
	if err != nil {
		return nil, err
	}
	echo.RegisterEchoServiceServer(s.GRPC, &echoService{prefix: "admin:"})
	return s, nil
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
	apiAddr   = "127.0.0.1:18001"
	adminAddr = "127.0.0.1:18011"
)

func main() {
	smoke.Main(func() {
		smoke.WaitPort(apiAddr, 5*time.Second)
		runTest()
	}, "grpcurl -plaintext -d '{\"message\":\"hello\"}' 127.0.0.1:18001 echo.EchoService/Echo")

	// smoke.Main returns after the container has shut down. The listeners must
	// be gone by then, not just the goroutines.
	smoke.AssertPortClosed(apiAddr)
	smoke.AssertPortClosed(adminAddr)
	fmt.Println("both listeners are closed after shutdown")
	fmt.Println("SMOKE OK")
}

// runTest calls both instances; fail exits non-zero.
func runTest() {
	// api: no prefix.
	api := newClient(apiAddr)
	defer api.Close()
	resp, err := echo.NewEchoServiceClient(api).Echo(context.Background(), &echo.EchoRequest{Message: "hello"})
	if err != nil {
		smoke.Fail("api echo: %v", err)
	}
	if resp.Message != "hello" {
		smoke.Fail("api echo: got %q want %q", resp.Message, "hello")
	}

	// business error: the handler's status reaches the caller unchanged.
	_, err = echo.NewEchoServiceClient(api).Echo(context.Background(), &echo.EchoRequest{Message: "fail"})
	st, ok := status.FromError(err)
	if !ok || st.Code() != codes.InvalidArgument || st.Message() != "echo refused" {
		smoke.Fail("business error: got %v, want InvalidArgument/echo refused", err)
	}
	fmt.Println("business error:", st.Code(), st.Message())

	// admin: different addr, its own Server bean.
	admin := newClient(adminAddr)
	defer admin.Close()
	resp, err = echo.NewEchoServiceClient(admin).Echo(context.Background(), &echo.EchoRequest{Message: "hello"})
	if err != nil {
		smoke.Fail("admin echo: %v", err)
	}
	if resp.Message != "admin:hello" {
		smoke.Fail("admin echo: got %q want %q", resp.Message, "admin:hello")
	}
	fmt.Println("admin echo:", resp.Message)
}

// newClient dials addr, retrying until the asynchronously bound listener
// answers: a "connection refused" right after startup is not a failure.
func newClient(addr string) *grpc.ClientConn {
	conn, err := grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		smoke.Fail("dial %s: %v", addr, err)
	}
	for start := time.Now(); ; {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		_, err = echo.NewEchoServiceClient(conn).Echo(ctx, &echo.EchoRequest{Message: "probe"})
		cancel()
		if err == nil || time.Since(start) > 5*time.Second {
			if err != nil {
				smoke.Fail("dial %s never answered: %v", addr, err)
			}
			return conn
		}
		time.Sleep(50 * time.Millisecond)
	}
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
