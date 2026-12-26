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
// method, registered through the application's Server bean. The client uses
// grpc.ClientConn.NewStream directly
// — no generated stubs — and the app self-asserts the ordered replies and the
// clean end of both streams.
package main

import (
	"context"
	"fmt"
	"io"
	"time"

	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/cloud/smoke"
	"go-spring.org/spring/gs"
	StarterGoZeroZRPC "go-spring.org/starter-go-zero/zrpc"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/protobuf/types/known/wrapperspb"
)

func init() {
	gs.Provide(func() StarterGoZeroZRPC.Server { return apiServer{} }).Name("go-zero-zrpc")
}

// apiServer registers the hand-written streaming service on a server built by
// NewInstance. zrpc builds the *grpc.Server when the server starts, so the
// registration is a ServiceRegistrar handed to NewInstance, not code that runs
// here.
type apiServer struct{}

func (apiServer) Build(_ context.Context, _ string, config StarterGoZeroZRPC.Config, _ *inbound.Runtime) (*StarterGoZeroZRPC.Instance, error) {
	register := func(_ string, s *grpc.Server) error {
		s.RegisterService(&numbersServiceDesc, &numbersService{})
		return nil
	}
	return StarterGoZeroZRPC.NewInstance(config, nil, register)
}

func main() {
	smoke.Run(runTest, "the example.v1.Numbers streams are up; ./check.sh is the executable client.")
}

// runTest drives both stream modes over real gRPC and checks the result. fail
// exits non-zero.
//
// The parameter is what the self-test is given: the address the
// spring.go-zero-zrpc entry listens on.
func runTest(ctx context.Context, ts *struct {
	Addr string `value:"${spring.go-zero-zrpc.addr}"`
}) {
	conn := dial(ts.Addr)
	defer func() { _ = conn.Close() }()

	// Server streaming: Count(5) must deliver 1..5 in order and then close.
	got := countNumbers(ctx, conn, 5)
	fmt.Println("server streaming, Count(5) delivered:", got)
	if len(got) != 5 {
		smoke.Fail("Count: got %v, want five numbers", got)
	}
	for i, v := range got {
		if v != int32(i+1) {
			smoke.Fail("Count: reply %d is %d, want %d", i, v, i+1)
		}
	}
	fmt.Println("PASS: server streaming delivered 1..5 in order and closed cleanly")

	// Client streaming: Sum(1..10) must answer 55, then the stream ends.
	sum := sumNumbers(ctx, conn, 10)
	fmt.Println("client streaming, Sum(1..10) =", sum)
	if sum != 55 {
		smoke.Fail("Sum: got %d, want 55", sum)
	}
	fmt.Println("PASS: client streaming summed 1..10 and closed cleanly")
}

// countNumbers opens a server-streaming Count stream, sends its single request
// and reads replies until io.EOF. It retries as a whole, since the server may
// still be binding when the self-test starts.
func countNumbers(ctx context.Context, conn *grpc.ClientConn, n int32) []int32 {
	var got []int32
	smoke.Retry(func() error {
		var err error
		got, err = tryCount(ctx, conn, n)
		return err
	}, 5*time.Second, "Count")
	return got
}

func tryCount(ctx context.Context, conn *grpc.ClientConn, n int32) ([]int32, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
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
func sumNumbers(ctx context.Context, conn *grpc.ClientConn, n int32) int32 {
	var sum int32
	smoke.Retry(func() error {
		var err error
		sum, err = trySum(ctx, conn, n)
		return err
	}, 5*time.Second, "Sum")
	return sum
}

func trySum(ctx context.Context, conn *grpc.ClientConn, n int32) (int32, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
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
		smoke.Fail("dial %s: %v", addr, err)
	}
	return conn
}
