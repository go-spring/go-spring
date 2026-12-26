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
// Command example is starter-trpc's tracing example. Every tRPC call is
// traced by the opentelemetry filter and exported over OTLP to an in-process
// receiver, and the handler opens a span of its own inside the framework's.
// The app self-asserts the collected trace and exits non-zero on failure.
package main

import (
	"context"
	"encoding/hex"
	"fmt"
	"net"
	"sync"
	"time"

	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/cloud/smoke"
	"go-spring.org/spring/gs"
	StarterTRPC "go-spring.org/starter-trpc"
	greetpb "go-spring.org/starter-trpc/examples/tracing/idl"
	"go.opentelemetry.io/otel"
	coltracepb "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	tracepb "go.opentelemetry.io/proto/otlp/trace/v1"
	"google.golang.org/grpc"
	"trpc.group/trpc-go/trpc-go/errs"
	_ "trpc.group/trpc-go/trpc-opentelemetry/oteltrpc"
)

func init() {
	gs.Provide(func() StarterTRPC.Server { return apiServer{} }).Name("trpc")
}

// apiServer registers this example's services on a server built by NewInstance.
type apiServer struct{}

func (apiServer) Build(ctx context.Context, name string, config StarterTRPC.Config, runtime *inbound.Runtime) (*StarterTRPC.Instance, error) {
	s, err := StarterTRPC.NewInstance()
	if err != nil {
		return nil, err
	}
	greetpb.RegisterGreeterService(s, &GreeterServiceImpl{})
	return s, nil
}

// GreeterServiceImpl implements the Greeter service defined in greet.proto.
type GreeterServiceImpl struct{}

// SayHi opens a span of its own inside the one the tracing filter opened for
// the call, so the trace shows the framework's view and the application's on
// the same timeline. The tracer comes from the global provider the plugin
// installed; the code does not name the backend.
func (s *GreeterServiceImpl) SayHi(ctx context.Context, req *greetpb.SayHiRequest) (*greetpb.SayHiReply, error) {
	ctx, span := otel.Tracer("greet").Start(ctx, "greet.compose")
	defer span.End()

	if req.Name == "fail" {
		return nil, errs.New(12001, "greeting refused")
	}
	return &greetpb.SayHiReply{Greeting: "Hello, " + req.Name + "!"}, nil
}

// otlpSink is the in-process OTLP/gRPC trace receiver. It keeps exported spans
// grouped by trace id so the example stays self-contained (no Jaeger).
type otlpSink struct {
	coltracepb.UnimplementedTraceServiceServer
	mu     sync.Mutex
	traces map[string][]*tracepb.Span
}

func (s *otlpSink) Export(_ context.Context, req *coltracepb.ExportTraceServiceRequest) (*coltracepb.ExportTraceServiceResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, rs := range req.ResourceSpans {
		for _, ss := range rs.ScopeSpans {
			for _, sp := range ss.Spans {
				id := hex.EncodeToString(sp.TraceId)
				s.traces[id] = append(s.traces[id], sp)
			}
		}
	}
	return &coltracepb.ExportTraceServiceResponse{}, nil
}

func (s *otlpSink) check() (bool, string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, spans := range s.traces {
		var haveClient, haveServer, haveHandler, haveError bool
		for _, sp := range spans {
			switch {
			case sp.Name == "trpc.helloworld.trace.Greeter/SayHi" && sp.Kind == tracepb.Span_SPAN_KIND_CLIENT:
				haveClient = true
			case sp.Name == "/trpc.helloworld.trace.Greeter/SayHi" && sp.Kind == tracepb.Span_SPAN_KIND_SERVER:
				haveServer = true
			case sp.Name == "greet.compose":
				haveHandler = true
			}
			if sp.Status != nil && sp.Status.Code == tracepb.Status_STATUS_CODE_ERROR {
				haveError = true
			}
		}
		if haveClient && haveServer && haveHandler && haveError {
			return true, ""
		}
	}
	var desc []string
	for _, spans := range s.traces {
		for _, sp := range spans {
			st := ""
			if sp.Status != nil {
				st = sp.Status.Code.String()
			}
			desc = append(desc, fmt.Sprintf("%s/%s/%s", sp.Name, sp.Kind.String(), st))
		}
	}
	return false, fmt.Sprintf("received %d trace(s); no trace holds a client span, a server span, the handler span and an error; spans=%v", len(s.traces), desc)
}

func main() {
	sink := &otlpSink{traces: make(map[string][]*tracepb.Span)}
	ln, err := net.Listen("tcp", "127.0.0.1:4317")
	if err != nil {
		panic(err)
	}
	srv := grpc.NewServer()
	coltracepb.RegisterTraceServiceServer(srv, sink)
	go func() { _ = srv.Serve(ln) }()
	defer srv.Stop()

	smoke.Run(func(ctx context.Context) { runTest(ctx, sink) }, "Follow the README commands in another terminal.")
}

// serviceName is what the tracing plugin names the resource: the app and
// server keys of trpc_go.yaml, joined with a dot.
const serviceName = "go-spring.starter-trpc-example-tracing"

// runTest makes two calls — one succeeding, one failing — and asserts the
// spans collected by the in-process OTLP receiver.
func runTest(ctx context.Context, sink *otlpSink) {
	proxy := greetpb.NewGreeterClientProxy()

	if _, err := proxy.SayHi(ctx, &greetpb.SayHiRequest{Name: "Go-Spring"}); err != nil {
		smoke.Fail("call SayHi: %v", err)
	}
	if _, err := proxy.SayHi(ctx, &greetpb.SayHiRequest{Name: "fail"}); errs.Code(err) != 12001 {
		smoke.Fail("call SayHi(fail): got %v, want code 12001", err)
	}

	smoke.Retry(func() error {
		ok, why := sink.check()
		if ok {
			return nil
		}
		return fmt.Errorf("%s", why)
	}, 20*time.Second, "otlp receiver to collect the trace")
	fmt.Println("tracing: a trace holds the client, server and handler spans; the failed call is flagged")
}
