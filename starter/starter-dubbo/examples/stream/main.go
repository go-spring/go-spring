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

// Command example is starter-dubbo's streaming example: one Triple RPC in each
// streaming mode — server streaming, client streaming and bidirectional
// streaming. The starter registers no service, so the RegisterFunc registers
// the generated handler; the streaming methods are ordinary server.MethodInfo
// entries produced by protoc-gen-go-triple.
//
// The app self-asserts all three modes against the running server and exits
// non-zero on failure.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"dubbo.apache.org/dubbo-go/v3/client"
	"dubbo.apache.org/dubbo-go/v3/server"
	"go-spring.org/spring/gs"
	StarterDubbo "go-spring.org/starter-dubbo"
	streampb "go-spring.org/starter-dubbo/examples/stream/idl/proto"
)

// smokeClient is the starter's *client.Client, captured when the container
// wires the bean below. RunSmoke starts the check before wiring completes, so
// dialClient waits for it. Exporting the bean as a Rooter is what makes an
// otherwise uninjected bean get built at all.
var smokeClient *client.Client

type clientRef struct{}

func dialClient() *client.Client {
	start := time.Now()
	for smokeClient == nil {
		if time.Since(start) > 30*time.Second {
			fail("starter client bean was never constructed")
		}
		time.Sleep(10 * time.Millisecond)
	}
	return smokeClient
}

func init() {
	// The starter registers no service: this RegisterFunc registers the
	// generated streaming handler.
	gs.Provide(func() StarterDubbo.RegisterFunc {
		return func(_ string, s *server.Server) error {
			return streampb.RegisterNumbersHandler(s, &NumbersProvider{})
		}
	}).Caller(1)

	gs.Provide(func(cli *client.Client) *clientRef {
		smokeClient = cli
		return &clientRef{}
	}).As[gs.Rooter]().Caller(1)
}

// NumbersProvider implements the Numbers service defined in stream.proto.
type NumbersProvider struct{}

// Count is server streaming: the request names how many numbers to send, and
// returning nil after the last Send ends the stream cleanly.
func (p *NumbersProvider) Count(_ context.Context, req *streampb.CountRequest, stream streampb.Numbers_CountServer) error {
	for i := int32(1); i <= req.N; i++ {
		if err := stream.Send(&streampb.Number{Value: i}); err != nil {
			return err
		}
	}
	return nil
}

// Sum is client streaming: Recv reports false when the client closes its side
// (reported as io.EOF through Err), then the handler answers once.
func (p *NumbersProvider) Sum(_ context.Context, stream streampb.Numbers_SumServer) (*streampb.SumResponse, error) {
	var sum, count int32
	for stream.Recv() {
		sum += stream.Msg().Value
		count++
	}
	if err := stream.Err(); err != nil {
		return nil, err
	}
	return &streampb.SumResponse{Sum: sum, Count: count}, nil
}

// Talk is bidirectional streaming: each line the client sends is echoed back
// at once, so the two directions interleave. The loop ends with io.EOF when
// the client closes its side.
func (p *NumbersProvider) Talk(_ context.Context, stream streampb.Numbers_TalkServer) error {
	for {
		line, err := stream.Recv()
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		if err := stream.Send(&streampb.Line{Text: line.Text, Speaker: "server"}); err != nil {
			return err
		}
	}
}

const addr = "127.0.0.1:20000"

func main() {
	gs.RunSmoke(func() {
		runTest()
	}, "Follow the README commands in another terminal.")
}

// runTest drives the three streaming modes. Each stream is opened with a
// bounded retry because the self-test starts with the process, before the
// server has finished wiring.
func runTest() {
	ctx := context.Background()
	waitForServer(addr)
	svc := dial(addr)

	// Server streaming: Recv returns false once the server has closed the
	// stream; Err then reports any non-EOF error.
	count := openStream(func() (streampb.Numbers_CountClient, error) {
		return svc.Count(ctx, &streampb.CountRequest{N: 5})
	})
	var got []int32
	for count.Recv() {
		got = append(got, count.Msg().Value)
	}
	if err := count.Err(); err != nil {
		fail("Count recv: %v", err)
	}
	if fmt.Sprint(got) != "[1 2 3 4 5]" {
		fail("Count: got %v, want 1..5", got)
	}
	if err := count.Close(); err != nil {
		fail("Count close: %v", err)
	}
	fmt.Println("server streaming, Count(5) delivered:", got)

	// Client streaming: send until the payload is done, then CloseAndRecv for
	// the single answer.
	sum := openStream(func() (streampb.Numbers_SumClient, error) {
		return svc.Sum(ctx)
	})
	for i := int32(1); i <= 10; i++ {
		if err := sum.Send(&streampb.Number{Value: i}); err != nil {
			fail("Sum send: %v", err)
		}
	}
	rsp, err := sum.CloseAndRecv()
	if err != nil {
		fail("Sum CloseAndRecv: %v", err)
	}
	if rsp.Sum != 55 || rsp.Count != 10 {
		fail("Sum: got %d over %d, want 55 over 10", rsp.Sum, rsp.Count)
	}
	fmt.Printf("client streaming, Sum(1..10) = %d over %d messages\n", rsp.Sum, rsp.Count)

	// Bidirectional streaming: one stream carries both directions. The lines
	// are sent first and read afterwards for a deterministic check; the server
	// echoes each as it arrives.
	talk := openStream(func() (streampb.Numbers_TalkClient, error) {
		return svc.Talk(ctx)
	})
	for _, text := range []string{"one", "two", "three"} {
		if err := talk.Send(&streampb.Line{Text: text, Speaker: "client"}); err != nil {
			fail("Talk send: %v", err)
		}
	}
	if err := talk.CloseRequest(); err != nil {
		fail("Talk CloseRequest: %v", err)
	}
	var echoed []string
	for {
		line, err := talk.Recv()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			fail("Talk recv: %v", err)
		}
		if line.Speaker != "server" {
			fail("Talk: line %q came back with speaker %q", line.Text, line.Speaker)
		}
		echoed = append(echoed, line.Text)
	}
	if err := talk.CloseResponse(); err != nil {
		fail("Talk CloseResponse: %v", err)
	}
	if fmt.Sprint(echoed) != "[one two three]" {
		fail("Talk: got %v", echoed)
	}
	fmt.Println("bidirectional streaming, Talk echoed:", echoed)

	// The marker check.sh greps: a zero exit alone would also cover a process
	// that shut down before the assertions ran.
	fmt.Println("SMOKE OK")
}

// waitForServer blocks until addr accepts a connection, bounded to 5s. Opening
// a stream does not connect eagerly, so the client would otherwise fail its
// first receive if the server's listener is still starting.
func waitForServer(addr string) {
	start := time.Now()
	for {
		conn, err := net.DialTimeout("tcp", addr, 200*time.Millisecond)
		if err == nil {
			_ = conn.Close()
			return
		}
		if time.Since(start) > 5*time.Second {
			fail("server %s did not start: %v", addr, err)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// dial creates a direct client for addr and the Numbers service on it. No
// registry is involved: the client dials the address configured for the
// server.
func dial(addr string) streampb.Numbers {
	svc, err := streampb.NewNumbers(dialClient(), client.WithURL(addr))
	if err != nil {
		fail("create Numbers service for %s: %v", addr, err)
	}
	return svc
}

// openStream retries opening a stream until the server is up, bounded to 5s,
// so the smoke test does not depend on a fixed startup sleep.
func openStream[T any](open func() (T, error)) T {
	start := time.Now()
	for {
		stream, err := open()
		if err == nil {
			return stream
		}
		if time.Since(start) > 5*time.Second {
			fail("open stream: %v", err)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "FAIL: "+format+"\n", args...)
	os.Exit(1)
}

// init sets the working directory of the application to the directory where
// this source file resides, so relative config loading works from any cwd.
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
