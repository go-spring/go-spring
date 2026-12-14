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

// Command example exercises all three gRPC streaming shapes on one kratos gRPC
// server: server-streaming, client-streaming and bidirectional. The service is
// a hand-written grpc.ServiceDesc, so no protoc step is needed; the client
// drives raw grpc.ClientConn.NewStream. The app self-asserts every shape.
package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"go-spring.org/spring/gs"
	StarterKratosGRPC "go-spring.org/starter-kratos/grpc"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/protobuf/types/known/wrapperspb"
)

const (
	addr        = "127.0.0.1:18121"
	serviceName = "stream.Echo"
)

func init() {
	gs.Provide(func() StarterKratosGRPC.RegisterFunc {
		return func(_ string, s *StarterKratosGRPC.Server) error {
			s.GRPC().RegisterService(&echoServiceDesc, echoService{})
			return nil
		}
	}).Name("apiRegister").Caller(1)
}

// streamService is the handler interface grpc.RegisterService requires for the
// three streaming methods.
type streamService interface {
	Feed(*wrapperspb.StringValue, grpc.ServerStream) error
	Collect(grpc.ServerStream) error
	Chat(grpc.ServerStream) error
}

type echoService struct{}

// Feed is server-streaming: one request, three replies.
func (echoService) Feed(req *wrapperspb.StringValue, stream grpc.ServerStream) error {
	for i := 0; i < 3; i++ {
		if err := stream.SendMsg(wrapperspb.String(fmt.Sprintf("%s-%d", req.GetValue(), i))); err != nil {
			return err
		}
	}
	return nil
}

// Collect is client-streaming: many requests, one reply joining them.
func (echoService) Collect(stream grpc.ServerStream) error {
	var names []string
	for {
		in := new(wrapperspb.StringValue)
		err := stream.RecvMsg(in)
		if err == io.EOF {
			return stream.SendMsg(wrapperspb.String(strings.Join(names, ",")))
		}
		if err != nil {
			return err
		}
		names = append(names, in.GetValue())
	}
}

// Chat is bidirectional: every message is echoed until the client half-closes.
func (echoService) Chat(stream grpc.ServerStream) error {
	for {
		in := new(wrapperspb.StringValue)
		err := stream.RecvMsg(in)
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if err := stream.SendMsg(wrapperspb.String("echo:" + in.GetValue())); err != nil {
			return err
		}
	}
}

var echoServiceDesc = grpc.ServiceDesc{
	ServiceName: serviceName,
	HandlerType: (*streamService)(nil),
	Streams: []grpc.StreamDesc{
		{
			StreamName:    "Feed",
			Handler:       feedHandler,
			ServerStreams: true,
		},
		{
			StreamName:    "Collect",
			Handler:       collectHandler,
			ClientStreams: true,
		},
		{
			StreamName:    "Chat",
			Handler:       chatHandler,
			ServerStreams: true,
			ClientStreams: true,
		},
	},
	Metadata: "stream.proto",
}

func feedHandler(srv any, stream grpc.ServerStream) error {
	in := new(wrapperspb.StringValue)
	if err := stream.RecvMsg(in); err != nil {
		return err
	}
	return srv.(streamService).Feed(in, stream)
}

func collectHandler(srv any, stream grpc.ServerStream) error {
	return srv.(streamService).Collect(stream)
}

func chatHandler(srv any, stream grpc.ServerStream) error {
	return srv.(streamService).Chat(stream)
}

func main() {
	gs.RunSmoke(func() {
		runTest()
	}, "grpcurl -plaintext -d '{\"value\":\"x\"}' 127.0.0.1:18121 stream.Echo/Feed")
}

func runTest() {
	conn, err := grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		fail("dial %s: %v", addr, err)
	}
	defer conn.Close()

	// Wait for the server to bind its listener.
	for start := time.Now(); ; {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		stream, serr := conn.NewStream(ctx, &grpc.StreamDesc{StreamName: "Feed", ServerStreams: true}, "/"+serviceName+"/Feed")
		if serr == nil {
			_ = stream.SendMsg(wrapperspb.String("x"))
			_ = stream.CloseSend()
			serr = stream.RecvMsg(new(wrapperspb.StringValue))
		}
		cancel()
		if serr == nil {
			break
		}
		if time.Since(start) > 8*time.Second {
			fail("server did not become ready: %v", serr)
		}
		time.Sleep(50 * time.Millisecond)
	}

	serverStream()
	clientStream(conn)
	bidiStream(conn)

	fmt.Println("SMOKE OK")
}

func serverStream() {
	conn, err := grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		fail("dial: %v", err)
	}
	defer conn.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	stream, err := conn.NewStream(ctx, &grpc.StreamDesc{StreamName: "Feed", ServerStreams: true}, "/"+serviceName+"/Feed")
	if err != nil {
		fail("new Feed stream: %v", err)
	}
	if err := stream.SendMsg(wrapperspb.String("tick")); err != nil {
		fail("Feed send: %v", err)
	}
	if err := stream.CloseSend(); err != nil {
		fail("Feed close: %v", err)
	}
	var got []string
	for {
		out := new(wrapperspb.StringValue)
		err := stream.RecvMsg(out)
		if err == io.EOF {
			break
		}
		if err != nil {
			fail("Feed recv: %v", err)
		}
		got = append(got, out.GetValue())
	}
	want := []string{"tick-0", "tick-1", "tick-2"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		fail("Feed: got %v want %v", got, want)
	}
	fmt.Println("server stream:", got)
}

func clientStream(conn *grpc.ClientConn) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	stream, err := conn.NewStream(ctx, &grpc.StreamDesc{StreamName: "Collect", ClientStreams: true}, "/"+serviceName+"/Collect")
	if err != nil {
		fail("new Collect stream: %v", err)
	}
	for _, name := range []string{"a", "b", "c"} {
		if err := stream.SendMsg(wrapperspb.String(name)); err != nil {
			fail("Collect send %s: %v", name, err)
		}
	}
	if err := stream.CloseSend(); err != nil {
		fail("Collect close: %v", err)
	}
	out := new(wrapperspb.StringValue)
	if err := stream.RecvMsg(out); err != nil {
		fail("Collect recv: %v", err)
	}
	if out.GetValue() != "a,b,c" {
		fail("Collect: got %q want %q", out.GetValue(), "a,b,c")
	}
	fmt.Println("client stream:", out.GetValue())
}

func bidiStream(conn *grpc.ClientConn) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	stream, err := conn.NewStream(ctx, &grpc.StreamDesc{StreamName: "Chat", ServerStreams: true, ClientStreams: true}, "/"+serviceName+"/Chat")
	if err != nil {
		fail("new Chat stream: %v", err)
	}
	for _, msg := range []string{"one", "two"} {
		if err := stream.SendMsg(wrapperspb.String(msg)); err != nil {
			fail("Chat send %s: %v", msg, err)
		}
		out := new(wrapperspb.StringValue)
		if err := stream.RecvMsg(out); err != nil {
			fail("Chat recv: %v", err)
		}
		if want := "echo:" + msg; out.GetValue() != want {
			fail("Chat: got %q want %q", out.GetValue(), want)
		}
		fmt.Printf("bidi stream: %s -> %s\n", msg, out.GetValue())
	}
	if err := stream.CloseSend(); err != nil {
		fail("Chat close: %v", err)
	}
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "FAIL: "+format+"\n", args...)
	os.Exit(1)
}

func init() {
	_, filename, _, ok := runtime.Caller(0)
	if ok {
		if err := os.Chdir(filepath.Dir(filename)); err != nil {
			panic(err)
		}
	}
}
