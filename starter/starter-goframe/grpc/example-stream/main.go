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

// Command example is starter-goframe/grpc's streaming example: one RPC in
// server-streaming mode and one in bidirectional-streaming mode. goframe adds
// no stream abstraction — the service is registered on Server.GRPC() exactly
// like a unary service, and grpcx's default stream tracing chain wraps each
// stream.
//
// The app self-asserts both modes against the running server and exits
// non-zero on failure.
package main

import (
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"go-spring.org/spring/gs"
	StarterGoFrameGRPC "go-spring.org/starter-goframe/grpc"
	"go-spring.org/starter-goframe/grpc/example-stream/idl/stream"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

func init() {
	// The streaming service is registered by an ADD-shape Driver: it starts
	// from DefaultDriver's standard assembly and adds the service on
	// Server.GRPC(), the same registrar a unary service uses. The entry's
	// ${driver} key names this bean.
	gs.Provide(func() StarterGoFrameGRPC.Driver { return streamDriver{} }).Name("streamDriver")
}

// streamDriver is an ADD-shape Driver: the standard assembly plus one service.
type streamDriver struct {
	StarterGoFrameGRPC.DefaultDriver
}

func (d streamDriver) CreateServer(ctx context.Context, name string, c StarterGoFrameGRPC.Config) (*StarterGoFrameGRPC.Server, error) {
	svr, err := d.DefaultDriver.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	stream.RegisterNumbersServer(svr.GRPC(), &numbersService{})
	return svr, nil
}

// numbersService implements the Numbers service defined in idl/stream.proto.
type numbersService struct {
	stream.UnimplementedNumbersServer
}

// Count is server streaming: the request names how many numbers to send, and
// the server streams them before returning, which ends the stream normally.
func (s *numbersService) Count(req *stream.CountRequest, out stream.Numbers_CountServer) error {
	for i := int32(1); i <= req.N; i++ {
		if err := out.Send(&stream.Number{Value: i}); err != nil {
			return err
		}
	}
	return nil
}

// Talk is bidirectional streaming: each line the client sends is echoed back
// at once, so the two directions interleave. The loop ends with io.EOF, when
// the client closes its side.
func (s *numbersService) Talk(in stream.Numbers_TalkServer) error {
	for {
		line, err := in.Recv()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if err := in.Send(&stream.Line{Text: line.Text, Speaker: "server"}); err != nil {
			return err
		}
	}
}

const addr = "127.0.0.1:8121"

func main() {
	gs.RunSmoke(func() {
		runTest()
	}, "Follow the README commands in another terminal.")

	// RunSmoke returns after the container has shut down. The listener must
	// be gone by then, not just the goroutines.
	assertPortClosed(addr)
	fmt.Println("stream server listener is closed after shutdown")
}

// runTest drives both streaming modes; any mismatch exits non-zero.
func runTest() {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	conn := dial(addr)
	defer conn.Close()
	client := stream.NewNumbersClient(conn)

	// Server streaming: the client opens the stream, then Recv returns
	// io.EOF once the server has finished sending and closed the stream.
	count := openCount(ctx, client, 5)
	var got []int32
	for {
		n, err := count.Recv()
		if err == io.EOF {
			break
		}
		if err != nil {
			fail("Count recv: %v", err)
		}
		got = append(got, n.Value)
	}
	fmt.Println("server streaming, Count(5) delivered:", got)
	if fmt.Sprint(got) != "[1 2 3 4 5]" {
		fail("Count: got %v, want 1..5", got)
	}
	// Bidirectional streaming: one stream carries both directions. The lines
	// are sent first and read afterwards for a deterministic check; the
	// server echoes each as it arrives.
	talk, err := client.Talk(ctx)
	if err != nil {
		fail("open Talk stream: %v", err)
	}
	for _, text := range []string{"one", "two", "three"} {
		if err := talk.Send(&stream.Line{Text: text, Speaker: "client"}); err != nil {
			fail("Talk send: %v", err)
		}
	}
	if err := talk.CloseSend(); err != nil {
		fail("Talk CloseSend: %v", err)
	}
	var echoed []string
	for {
		line, err := talk.Recv()
		if err == io.EOF {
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
	fmt.Println("bidirectional streaming, Talk echoed:", echoed)
	if fmt.Sprint(echoed) != "[one two three]" {
		fail("Talk: got %v, want [one two three]", echoed)
	}
}

// openCount opens a Count stream, retrying until the server is up: the
// self-test starts with the process, before the container has finished wiring.
func openCount(ctx context.Context, client stream.NumbersClient, n int32) stream.Numbers_CountClient {
	for start := time.Now(); ; {
		s, err := client.Count(ctx, &stream.CountRequest{N: n})
		if err == nil {
			return s
		}
		if time.Since(start) > 5*time.Second {
			fail("open Count stream: %v", err)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// dial builds a lazy client connection; the first RPC is what waits for the
// listener, and openCount retries it.
func dial(target string) *grpc.ClientConn {
	conn, err := grpc.NewClient(target, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		fail("dial %s: %v", target, err)
	}
	return conn
}

// assertPortClosed fails unless dialing addr is refused.
func assertPortClosed(target string) {
	conn, err := net.DialTimeout("tcp", target, time.Second)
	if err == nil {
		_ = conn.Close()
		fail("%s still accepts connections after shutdown", target)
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
