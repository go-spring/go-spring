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

// Command example is starter-kitex's streaming example: one method in each of
// the three streaming modes Kitex supports for Thrift — server streaming,
// client streaming and bidirectional streaming. The stubs are generated with
// `kitex -streamx`, which emits the streamx client/server shape over the
// TTHeaderStreaming protocol; the starter itself needs no streaming-specific
// configuration.
//
// The app self-asserts every mode against the running server and exits
// non-zero on failure.
package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"time"

	"github.com/cloudwego/kitex/client"
	"github.com/cloudwego/kitex/pkg/endpoint/cep"
	"github.com/cloudwego/kitex/pkg/endpoint/sep"
	"github.com/cloudwego/kitex/pkg/streaming"
	"github.com/cloudwego/kitex/server"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/smoke"
	StarterKitex "go-spring.org/starter-kitex"
	nums "go-spring.org/starter-kitex/examples/stream/kitex_gen/nums"
	"go-spring.org/starter-kitex/examples/stream/kitex_gen/nums/numbers"
)

// streamCounts prove the stream middleware installed through
// server.WithStreamOptions / client.WithStreamOptions ran: one increment per
// stream opened, not per message.
var streamCounts struct {
	server, client atomic.Int64
}

// activeHandlers counts handlers still running. After every stream has ended
// it must be zero, which is the leak check: a handler stuck after its client
// observed io.EOF would keep it above zero.
var activeHandlers atomic.Int64

// countingServerStreamMW is a server stream middleware: it wraps the whole
// stream once, before any message crosses it.
func countingServerStreamMW(next sep.StreamEndpoint) sep.StreamEndpoint {
	return func(ctx context.Context, st streaming.ServerStream) error {
		streamCounts.server.Add(1)
		return next(ctx, st)
	}
}

// countingClientStreamMW is the client side of the same count.
func countingClientStreamMW(next cep.StreamEndpoint) cep.StreamEndpoint {
	return func(ctx context.Context) (streaming.ClientStream, error) {
		streamCounts.client.Add(1)
		return next(ctx)
	}
}

func init() {
	gs.Provide(func(svc *NumbersServiceImpl) StarterKitex.Server { return &apiServer{svc: svc} }).Name("kitex")
	gs.Provide(func() *NumbersServiceImpl { return &NumbersServiceImpl{} }).Name("numbersService")
}

// apiServer registers this example's services on a server built by NewInstance.
type apiServer struct {
	svc *NumbersServiceImpl
}

// Build passes the native stream option, then registers the service on the
// server it built.
func (s *apiServer) Build(ctx context.Context, name string, config StarterKitex.Config, _ *inbound.Runtime) (*StarterKitex.Instance, error) {
	instance, err := StarterKitex.NewInstance(config,
		server.WithStreamOptions(server.WithStreamMiddleware(countingServerStreamMW)),
	)
	if err != nil {
		return nil, err
	}
	return instance, numbers.RegisterService(instance.Server, s.svc)
}

// NumbersServiceImpl implements the Numbers service defined in stream.thrift.
type NumbersServiceImpl struct{}

// Count is server streaming: the request names how many numbers to send, and
// the handler streams them before returning, which ends the stream.
func (s *NumbersServiceImpl) Count(ctx context.Context, req *nums.CountRequest, st nums.Numbers_CountServer) error {
	activeHandlers.Add(1)
	defer activeHandlers.Add(-1)
	for i := int32(1); i <= req.N; i++ {
		if err := st.Send(ctx, &nums.Number{Value: i}); err != nil {
			return err
		}
	}
	return nil
}

// Sum is client streaming: the handler receives until the client closes its
// side — which Recv reports as io.EOF — then answers once with SendAndClose.
func (s *NumbersServiceImpl) Sum(ctx context.Context, st nums.Numbers_SumServer) error {
	activeHandlers.Add(1)
	defer activeHandlers.Add(-1)
	var sum, count int32
	for {
		n, err := st.Recv(ctx)
		if err == io.EOF {
			return st.SendAndClose(ctx, &nums.SumResponse{Sum: sum, Count: count})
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
func (s *NumbersServiceImpl) Talk(ctx context.Context, st nums.Numbers_TalkServer) error {
	activeHandlers.Add(1)
	defer activeHandlers.Add(-1)
	for {
		line, err := st.Recv(ctx)
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if err := st.Send(ctx, &nums.Line{Text: line.Text, Speaker: "server"}); err != nil {
			return err
		}
	}
}

func main() {
	smoke.Main(func() {
		runTest()
		fmt.Println("SMOKE OK")
	}, "Numbers listens on :8891; follow the README commands in another terminal.")
}

// runTest drives the three streaming modes, checks the stream middleware on
// both sides and proves no handler outlives its stream. It exits non-zero on
// the first failed assertion.
func runTest() {
	// The self-test starts with the process, before the container has finished
	// wiring. Kitex binds inside Run, so wait for the port first; opening a
	// stream against a not-yet-listening server can leave the client stuck.
	smoke.WaitPort("127.0.0.1:8891", 5*time.Second)

	ctx := context.Background()
	cli, err := numbers.NewClient("numbers",
		client.WithHostPorts("127.0.0.1:8891"),
		client.WithStreamOptions(client.WithStreamMiddleware(countingClientStreamMW)),
	)
	if err != nil {
		smoke.Fail("create client: %v", err)
	}

	// ---- server streaming: loop Recv until io.EOF ----
	count := openCount(ctx, cli, 5)
	var got []int32
	for {
		n, err := count.Recv(ctx)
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

	// ---- client streaming: Send until done, then CloseAndRecv ----
	sum := openSum(ctx, cli)
	for i := int32(1); i <= 10; i++ {
		if err := sum.Send(ctx, &nums.Number{Value: i}); err != nil {
			smoke.Fail("Sum send: %v", err)
		}
	}
	rsp, err := sum.CloseAndRecv(ctx)
	if err != nil {
		smoke.Fail("Sum CloseAndRecv: %v", err)
	}
	fmt.Printf("client streaming, Sum(1..10) = %d over %d messages\n", rsp.Sum, rsp.Count)
	if rsp.Sum != 55 || rsp.Count != 10 {
		smoke.Fail("Sum: got %d over %d, want 55 over 10", rsp.Sum, rsp.Count)
	}

	// ---- bidirectional streaming: send, CloseSend, then read the echoes ----
	talk := openTalk(ctx, cli)
	for _, text := range []string{"one", "two", "three"} {
		if err := talk.Send(ctx, &nums.Line{Text: text, Speaker: "client"}); err != nil {
			smoke.Fail("Talk send: %v", err)
		}
	}
	if err := talk.CloseSend(ctx); err != nil {
		smoke.Fail("Talk CloseSend: %v", err)
	}
	var echoed []string
	for {
		line, err := talk.Recv(ctx)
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

	// Both WithStreamOptions hooks ran once per opened stream.
	if got := streamCounts.server.Load(); got != 3 {
		smoke.Fail("server stream middleware counted %d streams, want 3", got)
	}
	if got := streamCounts.client.Load(); got != 3 {
		smoke.Fail("client stream middleware counted %d streams, want 3", got)
	}
	fmt.Printf("stream middleware stream counts: server=%d client=%d\n",
		streamCounts.server.Load(), streamCounts.client.Load())

	// No handler may outlive the streams it served. Recv already returned
	// io.EOF, so every handler must have returned by now.
	deadline := time.Now().Add(2 * time.Second)
	for activeHandlers.Load() != 0 {
		if time.Now().After(deadline) {
			smoke.Fail("%d stream handlers still running after their streams closed", activeHandlers.Load())
		}
		time.Sleep(10 * time.Millisecond)
	}
	fmt.Println("no stream handler left running after close")
}

// openCount opens a server-streaming stream. It fails rather than retrying:
// waitForServer has already made the server reachable, and a client whose
// connection was closed mid-race can stay stuck on streaming calls.
func openCount(ctx context.Context, cli numbers.Client, n int32) numbers.Numbers_CountClient {
	st, err := cli.Count(ctx, &nums.CountRequest{N: n})
	if err != nil {
		smoke.Fail("open Count stream: %v", err)
	}
	return st
}

func openSum(ctx context.Context, cli numbers.Client) numbers.Numbers_SumClient {
	st, err := cli.Sum(ctx)
	if err != nil {
		smoke.Fail("open Sum stream: %v", err)
	}
	return st
}

func openTalk(ctx context.Context, cli numbers.Client) numbers.Numbers_TalkClient {
	st, err := cli.Talk(ctx)
	if err != nil {
		smoke.Fail("open Talk stream: %v", err)
	}
	return st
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
