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

// Command example is the goframe/grpc example: two configured instances served
// by one RegisterFunc bean that dispatches on the instance name it is handed —
// the admin instance prefixes its echo, the api instance does not.
package main

import (
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"go-spring.org/spring/gs"
	StarterGoFrameGRPC "go-spring.org/starter-goframe/grpc"
	"go-spring.org/starter-goframe/grpc/examples/basic/idl/echo"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
)

func init() {
	// One RegisterFunc serves both instances: the prefix follows the name.
	gs.Provide(func() StarterGoFrameGRPC.RegisterFunc {
		return func(name string, s *StarterGoFrameGRPC.Server) error {
			prefix := ""
			if name == "admin" {
				prefix = "admin:"
			}
			echo.RegisterEchoServiceServer(s.GRPC(), &echoService{prefix: prefix})
			return nil
		}
	}).Caller(1)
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
	gs.RunSmoke(func() {
		time.Sleep(500 * time.Millisecond)
		runTest()
	}, "grpcurl -plaintext -d '{\"message\":\"hello\"}' 127.0.0.1:18001 echo.EchoService/Echo")

	// RunSmoke returns after the container has shut down. The listeners must
	// be gone by then, not just the goroutines.
	assertPortClosed(apiAddr)
	assertPortClosed(adminAddr)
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
		fail("api echo: %v", err)
	}
	if resp.Message != "hello" {
		fail("api echo: got %q want %q", resp.Message, "hello")
	}

	// business error: the handler's status reaches the caller unchanged.
	_, err = echo.NewEchoServiceClient(api).Echo(context.Background(), &echo.EchoRequest{Message: "fail"})
	st, ok := status.FromError(err)
	if !ok || st.Code() != codes.InvalidArgument || st.Message() != "echo refused" {
		fail("business error: got %v, want InvalidArgument/echo refused", err)
	}
	fmt.Println("business error:", st.Code(), st.Message())

	// admin: different addr, name-dispatched prefix.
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
