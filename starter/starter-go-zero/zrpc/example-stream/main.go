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

// Command example is the go-zero/zrpc streaming example: one hand-written
// grpc.ServiceDesc carrying a server-streaming method and a client-streaming
// method, registered through a REPLACE Driver. The client uses
// grpc.ClientConn.NewStream directly — no generated stubs — and the app
// self-asserts the ordered replies and the clean end of both streams.
package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/zeromicro/go-zero/zrpc"
	"go-spring.org/spring/gs"
	StarterGoZeroZRPC "go-spring.org/starter-go-zero/zrpc"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/protobuf/types/known/wrapperspb"
)

func init() {
	gs.Provide(func() StarterGoZeroZRPC.Driver { return streamDriver{} }).Name("streamDriver").Caller(1)
}

// streamDriver is the REPLACE shape: zrpc has no service-registration handle,
// so a serving server is built here with the register callback in hand.
type streamDriver struct{}

func (streamDriver) CreateServer(_ context.Context, _ string, c StarterGoZeroZRPC.Config) (*StarterGoZeroZRPC.Server, error) {
	conf := c.RpcServerConf()
	// The starter binds only addr, name and driver. Health and Timeout are
	// native settings the example adds; streaming itself needs no special
	// field.
	conf.Health = true
	conf.Timeout = 2000

	svr := zrpc.MustNewServer(conf, func(s *grpc.Server) {
		s.RegisterService(&numbersServiceDesc, &numbersService{})
	})
	return StarterGoZeroZRPC.NewServer(c, svr), nil
}

func main() {
	gs.RunSmoke(runTest, "the example.v1.Numbers streams are up; ./check.sh is the executable client.")
}

// runTest drives both stream modes over real gRPC and checks the result. fail
// exits non-zero.
func runTest() {
	conn := dial("127.0.0.1:8081")
	defer func() { _ = conn.Close() }()

	// Server streaming: Count(5) must deliver 1..5 in order and then close.
	got := countNumbers(conn, 5)
	fmt.Println("server streaming, Count(5) delivered:", got)
	if len(got) != 5 {
		fail("Count: got %v, want five numbers", got)
	}
	for i, v := range got {
		if v != int32(i+1) {
			fail("Count: reply %d is %d, want %d", i, v, i+1)
		}
	}
	fmt.Println("PASS: server streaming delivered 1..5 in order and closed cleanly")

	// Client streaming: Sum(1..10) must answer 55, then the stream ends.
	sum := sumNumbers(conn, 10)
	fmt.Println("client streaming, Sum(1..10) =", sum)
	if sum != 55 {
		fail("Sum: got %d, want 55", sum)
	}
	fmt.Println("PASS: client streaming summed 1..10 and closed cleanly")
}

// countNumbers opens a server-streaming Count stream, sends its single request
// and reads replies until io.EOF. It retries as a whole until the server is
// up: the self-test starts with the process, before Go-Spring has wired and
// started the server.
func countNumbers(conn *grpc.ClientConn, n int32) []int32 {
	var got []int32
	var err error
	for start := time.Now(); ; {
		if got, err = tryCount(conn, n); err == nil {
			return got
		}
		if time.Since(start) > 5*time.Second {
			fail("Count: %v", err)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func tryCount(conn *grpc.ClientConn, n int32) ([]int32, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	stream, err := conn.NewStream(ctx, &grpc.StreamDesc{ServerStreams: true}, countMethod)
	if err != nil {
		return nil, err
	}
	if err := stream.SendMsg(wrapperspb.Int32(n)); err != nil {
		return nil, err
	}
	if err := stream.CloseSend(); err != nil {
		return nil, err
	}
	var got []int32
	for {
		response := new(wrapperspb.Int32Value)
		err := stream.RecvMsg(response)
		if err == io.EOF {
			return got, nil
		}
		if err != nil {
			return nil, err
		}
		got = append(got, response.GetValue())
	}
}

// sumNumbers opens a client-streaming Sum stream, sends 1..n, then reads the
// single answer and requires the clean end after it.
func sumNumbers(conn *grpc.ClientConn, n int32) int32 {
	var sum int32
	var err error
	for start := time.Now(); ; {
		if sum, err = trySum(conn, n); err == nil {
			return sum
		}
		if time.Since(start) > 5*time.Second {
			fail("Sum: %v", err)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func trySum(conn *grpc.ClientConn, n int32) (int32, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	stream, err := conn.NewStream(ctx, &grpc.StreamDesc{ClientStreams: true}, sumMethod)
	if err != nil {
		return 0, err
	}
	for i := int32(1); i <= n; i++ {
		if err := stream.SendMsg(wrapperspb.Int32(i)); err != nil {
			return 0, err
		}
	}
	if err := stream.CloseSend(); err != nil {
		return 0, err
	}
	total := new(wrapperspb.Int32Value)
	if err := stream.RecvMsg(total); err != nil {
		return 0, err
	}
	// The server answered once and returned; the next receive is the clean end.
	if err := stream.RecvMsg(new(wrapperspb.Int32Value)); err != io.EOF {
		return 0, fmt.Errorf("second receive returned %v, want io.EOF", err)
	}
	return total.GetValue(), nil
}

func dial(addr string) *grpc.ClientConn {
	conn, err := grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		fail("dial %s: %v", addr, err)
	}
	return conn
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
