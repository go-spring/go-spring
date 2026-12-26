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
	"strings"
	"time"

	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/cloud/smoke"
	"go-spring.org/spring/gs"
	StarterKratosGRPC "go-spring.org/starter-kratos/grpc"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/protobuf/types/known/wrapperspb"
)

const serviceName = "stream.Echo"

func init() {
	// One bean, one instance: the bean carries the entry's name (spring.kratos-grpc.api).
	gs.Provide(func() StarterKratosGRPC.Server { return apiServer{} }).Name("api")
}

// apiServer registers this example's streaming service on a server built by
// NewInstance.
type apiServer struct{}

func (apiServer) Build(ctx context.Context, _ string, config StarterKratosGRPC.Config, _ *inbound.Runtime) (*StarterKratosGRPC.Instance, error) {
	s, err := StarterKratosGRPC.NewInstance(config)
	if err != nil {
		return nil, err
	}
	s.GRPC.RegisterService(&echoServiceDesc, echoService{})
	return s, nil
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
	smoke.Run(runTest, "grpcurl -plaintext -d '{\"value\":\"x\"}' 127.0.0.1:18121 stream.Echo/Feed")
}

// The parameter is what the self-test is given: the address the
// spring.kratos-grpc.api entry listens on.
func runTest(ctx context.Context, ts *struct {
	Addr string `value:"${spring.kratos-grpc.api.addr}"`
}) {
	conn, err := grpc.NewClient(ts.Addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		smoke.Fail("dial %s: %v", ts.Addr, err)
	}
	defer conn.Close()

	// Wait for the server to bind its listener: one round trip through the
	// Feed stream, retried until it answers.
	smoke.Retry(func() error {
		ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		stream, err := conn.NewStream(ctx, &grpc.StreamDesc{StreamName: "Feed", ServerStreams: true}, "/"+serviceName+"/Feed")
		if err != nil {
			return err
		}
		_ = stream.SendMsg(wrapperspb.String("x"))
		_ = stream.CloseSend()
		return stream.RecvMsg(new(wrapperspb.StringValue))
	}, 8*time.Second, "server to become ready")

	serverStream(ctx, ts.Addr)
	clientStream(ctx, conn)
	bidiStream(ctx, conn)

}

func serverStream(ctx context.Context, addr string) {
	conn, err := grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		smoke.Fail("dial: %v", err)
	}
	defer conn.Close()
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	stream, err := conn.NewStream(ctx, &grpc.StreamDesc{StreamName: "Feed", ServerStreams: true}, "/"+serviceName+"/Feed")
	if err != nil {
		smoke.Fail("new Feed stream: %v", err)
	}
	if err := stream.SendMsg(wrapperspb.String("tick")); err != nil {
		smoke.Fail("Feed send: %v", err)
	}
	if err := stream.CloseSend(); err != nil {
		smoke.Fail("Feed close: %v", err)
	}
	var got []string
	for {
		out := new(wrapperspb.StringValue)
		err := stream.RecvMsg(out)
		if err == io.EOF {
			break
		}
		if err != nil {
			smoke.Fail("Feed recv: %v", err)
		}
		got = append(got, out.GetValue())
	}
	want := []string{"tick-0", "tick-1", "tick-2"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		smoke.Fail("Feed: got %v want %v", got, want)
	}
	fmt.Println("server stream:", got)
}

func clientStream(ctx context.Context, conn *grpc.ClientConn) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	stream, err := conn.NewStream(ctx, &grpc.StreamDesc{StreamName: "Collect", ClientStreams: true}, "/"+serviceName+"/Collect")
	if err != nil {
		smoke.Fail("new Collect stream: %v", err)
	}
	for _, name := range []string{"a", "b", "c"} {
		if err := stream.SendMsg(wrapperspb.String(name)); err != nil {
			smoke.Fail("Collect send %s: %v", name, err)
		}
	}
	if err := stream.CloseSend(); err != nil {
		smoke.Fail("Collect close: %v", err)
	}
	out := new(wrapperspb.StringValue)
	if err := stream.RecvMsg(out); err != nil {
		smoke.Fail("Collect recv: %v", err)
	}
	if out.GetValue() != "a,b,c" {
		smoke.Fail("Collect: got %q want %q", out.GetValue(), "a,b,c")
	}
	fmt.Println("client stream:", out.GetValue())
}

func bidiStream(ctx context.Context, conn *grpc.ClientConn) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	stream, err := conn.NewStream(ctx, &grpc.StreamDesc{StreamName: "Chat", ServerStreams: true, ClientStreams: true}, "/"+serviceName+"/Chat")
	if err != nil {
		smoke.Fail("new Chat stream: %v", err)
	}
	for _, msg := range []string{"one", "two"} {
		if err := stream.SendMsg(wrapperspb.String(msg)); err != nil {
			smoke.Fail("Chat send %s: %v", msg, err)
		}
		out := new(wrapperspb.StringValue)
		if err := stream.RecvMsg(out); err != nil {
			smoke.Fail("Chat recv: %v", err)
		}
		if want := "echo:" + msg; out.GetValue() != want {
			smoke.Fail("Chat: got %q want %q", out.GetValue(), want)
		}
		fmt.Printf("bidi stream: %s -> %s\n", msg, out.GetValue())
	}
	if err := stream.CloseSend(); err != nil {
		smoke.Fail("Chat close: %v", err)
	}
}
