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
	"strings"
	"sync"
	"time"

	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/cloud/smoke"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	StarterGoFrameGRPC "go-spring.org/starter-goframe/grpc"
	"go-spring.org/starter-goframe/grpc/helloworld"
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
	helloworld.Register(s.GRPC, &greetingService{})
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

// addr is the spring.goframe-grpc.api entry's address. It stays a constant
// because it is also used after smoke.Run returns, where the test
// parameter is no longer available.
const addr = "127.0.0.1:18091"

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
		ctx, cancel := context.WithTimeout(log.RootFields(), 5*time.Second)
		defer cancel()
		_ = provider.Shutdown(ctx)
	}()
	// The self-test reads the buffer through runTest's parameter.
	gs.Provide(func() *syncBuffer { return spans }).Name("spans")

	smoke.Run(runTest, "grpcurl -plaintext -d '{\"value\":\"world\"}' 127.0.0.1:18091 example.v1.Greeter/Greet")

	smoke.AssertPortClosed(addr)
	fmt.Println("listener is closed after shutdown")
}

// runTest makes a successful call and a failing one, then asserts the server
// span grpcx emits for both.
//
// The parameter is what the self-test is given: the buffer the stdout span
// exporter writes to, built before the application starts.
func runTest(ctx context.Context, ts *struct {
	Spans *syncBuffer `autowire:"spans"`
}) {
	conn, err := grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		smoke.Fail("dial: %v", err)
	}
	defer func() { _ = conn.Close() }()

	resp := waitGreet(ctx, conn, "world")
	if resp.GetValue() != "Hi, world" {
		smoke.Fail("Greet: got %q want %q", resp.GetValue(), "Hi, world")
	}
	fmt.Println("successful call:", resp.GetValue())

	if _, err := callGreet(ctx, conn, "", 3*time.Second); status.Code(err) != codes.InvalidArgument {
		smoke.Fail("Greet(empty): got %v want codes.InvalidArgument", err)
	}
	fmt.Println("failed call returned codes.InvalidArgument")

	// grpcx names the span after the method without the leading slash and marks
	// it SpanKindServer (2). The failed call carries an error status.
	body := ts.Spans.String()
	if !strings.Contains(body, `"Name": "`+helloworld.ServiceName+`/Greet"`) {
		smoke.Fail("no %s/Greet span exported: %q", helloworld.ServiceName, body)
	}
	if !strings.Contains(body, `"SpanKind": 2`) {
		smoke.Fail("exported span is not a server span: %q", body)
	}
	fmt.Println("stdout exporter emitted the Greet server span")
}

// waitGreet retries until the listener answers; Run binds it asynchronously.
func waitGreet(ctx context.Context, conn *grpc.ClientConn, name string) *wrapperspb.StringValue {
	var resp *wrapperspb.StringValue
	smoke.Retry(func() error {
		var err error
		resp, err = callGreet(ctx, conn, name, time.Second)
		return err
	}, 5*time.Second, "Greet("+name+")")
	return resp
}

func callGreet(ctx context.Context, conn *grpc.ClientConn, name string, timeout time.Duration) (*wrapperspb.StringValue, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	return helloworld.Greet(ctx, conn, name, nil)
}
