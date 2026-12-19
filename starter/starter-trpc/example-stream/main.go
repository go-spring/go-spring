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

// Command example is starter-trpc's streaming example: one RPC in each of
// the three streaming modes tRPC-Go supports — server streaming, client
// streaming and bidirectional streaming — plus the stream filters that count
// what crosses the streams. trpc_go.yaml needs nothing special for them.
//
// The app self-asserts all three modes against the running server and exits
// non-zero on failure.
package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/smoke"
	StarterTRPC "go-spring.org/starter-trpc"
	streampb "go-spring.org/starter-trpc/example-stream/idl"
	trpc "trpc.group/trpc-go/trpc-go"
)

func init() {
	gs.Provide(func() StarterTRPC.Server { return apiServer{} }).Name("trpc")
}

// apiServer registers this example's services on a server built by NewInstance.
type apiServer struct{}

func (apiServer) Build(ctx context.Context, name string, config StarterTRPC.Config, runtime *inbound.Runtime) (*StarterTRPC.Instance, error) {
	s, err := StarterTRPC.NewInstance(config)
	if err != nil {
		return nil, err
	}
	streampb.RegisterNumbersService(s, &NumbersServiceImpl{})
	return s, nil
}

// NumbersServiceImpl implements the Numbers service defined in stream.proto.
type NumbersServiceImpl struct{}

// Count is server streaming: the request names how many numbers to send, and
// the server streams them before the framework closes the stream.
func (s *NumbersServiceImpl) Count(req *streampb.CountRequest, stream streampb.Numbers_CountServer) error {
	for i := int32(1); i <= req.N; i++ {
		if err := stream.Send(&streampb.Number{Value: i}); err != nil {
			return err
		}
	}
	return nil
}

// Sum is client streaming: the server receives until the client closes its
// side — which Recv reports as io.EOF — then answers once with SendAndClose.
func (s *NumbersServiceImpl) Sum(stream streampb.Numbers_SumServer) error {
	var sum, count int32
	for {
		n, err := stream.Recv()
		if err == io.EOF {
			return stream.SendAndClose(&streampb.SumResponse{Sum: sum, Count: count})
		}
		if err != nil {
			return err
		}
		sum += n.Value
		count++
	}
}

// Talk is bidirectional streaming: each line the client sends is echoed back
// at once, so the two directions interleave. The loop ends with io.EOF, when
// the client closes its side.
func (s *NumbersServiceImpl) Talk(stream streampb.Numbers_TalkServer) error {
	for {
		line, err := stream.Recv()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if err := stream.Send(&streampb.Line{Text: line.Text, Speaker: "server"}); err != nil {
			return err
		}
	}
}

func main() {
	smoke.Main(func() {
		runTest()
	}, "Follow the README commands in another terminal.")
}

// openCount opens a server-streaming Count stream, retrying until the server
// is up: the self-test starts with the process, before the container has
// finished wiring.
func openCount(ctx context.Context, proxy streampb.NumbersClientProxy, n int32) streampb.Numbers_CountClient {
	var stream streampb.Numbers_CountClient
	var err error
	for start := time.Now(); ; {
		if stream, err = proxy.Count(ctx, &streampb.CountRequest{N: n}); err == nil {
			return stream
		}
		if time.Since(start) > 5*time.Second {
			smoke.Fail("open Count stream: %v", err)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// runTest drives the three streaming modes and checks what the stream
// filters counted. The proxy carries no option: its target comes from
// trpc_go.yaml.
func runTest() {
	ctx := trpc.BackgroundContext()
	proxy := streampb.NewNumbersClientProxy()

	// Server streaming: Recv returns io.EOF once the server has closed the
	// stream. tRPC-Go asks for the plain comparison — errors.Is would also
	// match a broken connection wrapped around io.EOF.
	count := openCount(ctx, proxy, 5)
	var got []int32
	for {
		n, err := count.Recv()
		if err == io.EOF {
			break
		}
		if err != nil {
			smoke.Fail("Count recv: %v", err)
		}
		got = append(got, n.Value)
	}
	fmt.Println("server streaming, Count(5) delivered:", got)
	if fmt.Sprint(got) != "[1 2 3 4 5]" {
		smoke.Fail("Count: got %v, want 1..5", got)
	}

	// Client streaming: Send as long as there is data, then CloseAndRecv for
	// the single answer.
	sum, err := proxy.Sum(ctx)
	if err != nil {
		smoke.Fail("open Sum stream: %v", err)
	}
	for i := int32(1); i <= 10; i++ {
		if err := sum.Send(&streampb.Number{Value: i}); err != nil {
			smoke.Fail("Sum send: %v", err)
		}
	}
	rsp, err := sum.CloseAndRecv()
	if err != nil {
		smoke.Fail("Sum CloseAndRecv: %v", err)
	}
	fmt.Printf("client streaming, Sum(1..10) = %d over %d messages\n", rsp.Sum, rsp.Count)
	if rsp.Sum != 55 || rsp.Count != 10 {
		smoke.Fail("Sum: got %d over %d, want 55 over 10", rsp.Sum, rsp.Count)
	}

	// Bidirectional streaming: one stream carries both directions. The lines
	// are sent first and read afterwards for a deterministic check; the
	// server echoes each as it arrives.
	talk, err := proxy.Talk(ctx)
	if err != nil {
		smoke.Fail("open Talk stream: %v", err)
	}
	for _, text := range []string{"one", "two", "three"} {
		if err := talk.Send(&streampb.Line{Text: text, Speaker: "client"}); err != nil {
			smoke.Fail("Talk send: %v", err)
		}
	}
	if err := talk.CloseSend(); err != nil {
		smoke.Fail("Talk CloseSend: %v", err)
	}
	var echoed []string
	for {
		line, err := talk.Recv()
		if err == io.EOF {
			break
		}
		if err != nil {
			smoke.Fail("Talk recv: %v", err)
		}
		if line.Speaker != "server" {
			smoke.Fail("Talk: line %q came back with speaker %q", line.Text, line.Speaker)
		}
		echoed = append(echoed, line.Text)
	}
	fmt.Println("bidirectional streaming, Talk echoed:", echoed)
	if fmt.Sprint(echoed) != "[one two three]" {
		smoke.Fail("Talk: got %v", echoed)
	}

	// The stream filters wrapped every stream on both sides: the server
	// received 1 + 10 + 3 messages and sent 5 + 1 + 3; the client the
	// reverse.
	check := func(name string, got, want int64) {
		if got != want {
			smoke.Fail("%s counted %d messages, want %d", name, got, want)
		}
		fmt.Printf("%s counted %d messages\n", name, got)
	}
	check("server stream filter, received", streamStats.serverRecv.Load(), 14)
	check("server stream filter, sent", streamStats.serverSent.Load(), 9)
	check("client stream filter, received", streamStats.clientRecv.Load(), 9)
	check("client stream filter, sent", streamStats.clientSent.Load(), 14)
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
