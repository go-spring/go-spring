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

// Command observability is the goframe/gRPC observability example. grpcx
// installs its tracing interceptors on every server; they export only after a
// global OpenTelemetry provider is installed. This example installs a stdout
// exporter in-process, makes a real gRPC call, and asserts the server span.
// Everything is offline.
package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/smoke"
	StarterGoFrameGRPC "go-spring.org/starter-goframe/grpc"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/exporters/stdout/stdouttrace"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/wrapperspb"
)

func init() {
	// One bean, one instance: the bean carries the entry's name (spring.goframe-grpc.api).
	// The service is declared by hand so the example needs no protoc step.
	gs.Provide(func() StarterGoFrameGRPC.Server { return apiServer{} }).Name("api")
}

// apiServer registers this example's services on a server built by NewInstance.
type apiServer struct{}

func (apiServer) Build(ctx context.Context, name string, config StarterGoFrameGRPC.Config,
	runtime *inbound.Runtime) (*StarterGoFrameGRPC.Instance, error) {
	s, err := StarterGoFrameGRPC.NewInstance(config)
	if err != nil {
		return nil, err
	}
	s.GRPC.RegisterService(&greeterServiceDesc, &greetingService{})
	return s, nil
}

// greetingService answers with a fixed prefix; an empty name is a business
// error, so the trace also records a non-OK status.
type greetingService struct{}

func (s *greetingService) Greet(_ context.Context, req *wrapperspb.StringValue) (*wrapperspb.StringValue, error) {
	if req.GetValue() == "" {
		return nil, status.Error(codes.InvalidArgument, "name is required")
	}
	return wrapperspb.String("Hi, " + req.GetValue()), nil
}

const (
	greeterServiceName = "example.v1.Greeter"
	greeterMethod      = "/" + greeterServiceName + "/Greet"
	addr               = "127.0.0.1:18091"
)

type greeterServer interface {
	Greet(ctx context.Context, req *wrapperspb.StringValue) (*wrapperspb.StringValue, error)
}

var greeterServiceDesc = grpc.ServiceDesc{
	ServiceName: greeterServiceName,
	HandlerType: (*greeterServer)(nil),
	Methods: []grpc.MethodDesc{
		{MethodName: "Greet", Handler: greetHandler},
	},
	Streams:  []grpc.StreamDesc{},
	Metadata: "example.proto",
}

func greetHandler(srv any, ctx context.Context, dec func(any) error, interceptor grpc.UnaryServerInterceptor) (any, error) {
	req := new(wrapperspb.StringValue)
	if err := dec(req); err != nil {
		return nil, err
	}
	if interceptor == nil {
		return srv.(greeterServer).Greet(ctx, req)
	}
	info := &grpc.UnaryServerInfo{Server: srv, FullMethod: greeterMethod}
	handler := func(ctx context.Context, req any) (any, error) {
		return srv.(greeterServer).Greet(ctx, req.(*wrapperspb.StringValue))
	}
	return interceptor(ctx, req, info, handler)
}

// syncBuffer collects what the stdout exporter writes, so the self-test can
// assert the span without re-reading the process stdout. The exporter may be
// called from server goroutines.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func main() {
	spans := &syncBuffer{}
	exporter, err := stdouttrace.New(
		stdouttrace.WithWriter(io.MultiWriter(os.Stdout, spans)),
		stdouttrace.WithPrettyPrint(),
		stdouttrace.WithoutTimestamps(),
	)
	if err != nil {
		smoke.Fail("create stdout span exporter: %v", err)
	}
	// WithSyncer exports each span when it ends, so the assertion does not
	// depend on a batching interval.
	provider := sdktrace.NewTracerProvider(sdktrace.WithSyncer(exporter))
	otel.SetTracerProvider(provider)
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = provider.Shutdown(ctx)
	}()

	smoke.Main(func() {
		smoke.WaitPort(addr, 5*time.Second)
		runTest(spans)
	}, "grpcurl -plaintext -d '{\"value\":\"world\"}' 127.0.0.1:18091 example.v1.Greeter/Greet")

	smoke.AssertPortClosed(addr)
	fmt.Println("listener is closed after shutdown")
	fmt.Println("SMOKE OK")
}

// runTest makes a successful call and a failing one, then asserts the server
// span grpcx emits for both.
func runTest(spans *syncBuffer) {
	conn, err := grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		smoke.Fail("dial: %v", err)
	}
	defer func() { _ = conn.Close() }()

	resp := waitGreet(conn, "world")
	if resp.GetValue() != "Hi, world" {
		smoke.Fail("Greet: got %q want %q", resp.GetValue(), "Hi, world")
	}
	fmt.Println("successful call:", resp.GetValue())

	if _, err := callGreet(conn, "", 3*time.Second); status.Code(err) != codes.InvalidArgument {
		smoke.Fail("Greet(empty): got %v want codes.InvalidArgument", err)
	}
	fmt.Println("failed call returned codes.InvalidArgument")

	// grpcx names the span after the method without the leading slash and marks
	// it SpanKindServer (2). The failed call carries an error status.
	body := spans.String()
	if !strings.Contains(body, `"Name": "`+greeterServiceName+`/Greet"`) {
		smoke.Fail("no %s/Greet span exported: %q", greeterServiceName, body)
	}
	if !strings.Contains(body, `"SpanKind": 2`) {
		smoke.Fail("exported span is not a server span: %q", body)
	}
	fmt.Println("stdout exporter emitted the Greet server span")
}

// waitGreet retries until the listener answers; Run binds it asynchronously.
func waitGreet(conn *grpc.ClientConn, name string) *wrapperspb.StringValue {
	deadline := time.Now().Add(5 * time.Second)
	for {
		resp, err := callGreet(conn, name, time.Second)
		if err == nil {
			return resp
		}
		if time.Now().After(deadline) {
			smoke.Fail("Greet(%q) never answered: %v", name, err)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func callGreet(conn *grpc.ClientConn, name string, timeout time.Duration) (*wrapperspb.StringValue, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	resp := new(wrapperspb.StringValue)
	err := conn.Invoke(ctx, greeterMethod, wrapperspb.String(name), resp)
	return resp, err
}

// init sets the working directory to the directory where this source file
// resides, so conf/app.properties resolves however the binary is launched.
func init() {
	var execDir string
	_, filename, _, ok := runtime.Caller(0)
	if ok {
		execDir = filepath.Dir(filename)
	}
	if err := os.Chdir(execDir); err != nil {
		panic(err)
	}
}
