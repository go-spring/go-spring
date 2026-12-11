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

// Command example-observability is the go-zero/zrpc observability example. A
// REPLACE Driver switches on the two agents that ship with go-zero: the
// Prometheus middleware counts calls on both sides and the prometheus agent
// serves them, while the tracing middleware opens a client and a server span
// per call and the file batcher writes them to a JSON-lines file. The app
// self-asserts the scraped metrics and the exported spans and exits non-zero
// on failure. Both checks are offline; no collector is needed.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/zeromicro/go-zero/core/prometheus"
	"github.com/zeromicro/go-zero/core/trace"
	"github.com/zeromicro/go-zero/zrpc"
	"go-spring.org/spring/gs"
	StarterGoZeroZRPC "go-spring.org/starter-go-zero/zrpc"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/wrapperspb"
)

const (
	// serverAddr is the zrpc listener the entry binds.
	serverAddr = "127.0.0.1:8081"
	// metricsAddr is the process-wide go-zero prometheus agent. It serves on
	// its own port, not on the gRPC listener.
	metricsAddr = "127.0.0.1:9103"
	metricsPath = "/metrics"
	// traceFile is the file batcher's endpoint. core/trace treats Endpoint as
	// a file path for Batcher="file" and appends JSON spans to it.
	traceFile = "traces/traces.json"
)

func init() {
	// The Driver is a bean so the entry's ${driver} key can select it. It
	// needs no injected handlers: the example's service is stateless.
	gs.Provide(func() StarterGoZeroZRPC.Driver {
		return observabilityDriver{}
	}).Name("observabilityDriver").Caller(1)
}

// observabilityDriver is the REPLACE shape. Besides registering the service,
// it fills the native ServiceConf fields the starter's three keys do not bind:
// the Prometheus agent and the tracing agent. zrpc starts both in
// RpcServerConf.SetUp when the server is built.
type observabilityDriver struct{}

func (observabilityDriver) CreateServer(_ context.Context, _ string, c StarterGoZeroZRPC.Config) (*StarterGoZeroZRPC.Server, error) {
	conf := c.RpcServerConf()

	// The middlewares are off at the struct's zero value; go-zero's
	// json:default only applies when it loads a config file. Switch on the two
	// this example demonstrates, on both sides of the call.
	conf.Middlewares.Trace = true
	conf.Middlewares.Prometheus = true

	// The Prometheus agent: a process-wide HTTP listener with its own port.
	conf.Prometheus = prometheus.Config{
		Host: "127.0.0.1",
		Port: 9103,
		Path: metricsPath,
	}

	// The tracing agent: "file" makes core/trace open Endpoint and write each
	// span as JSON through the stdout exporter, so no collector is involved.
	conf.Telemetry = trace.Config{
		Name:     c.Name,
		Endpoint: traceFile,
		Batcher:  "file",
		Sampler:  1.0,
	}

	// The exporter creates the file but not its directory, and the directory
	// is gitignored, so make it first. The batcher appends, so drop the
	// previous run's file to keep the assertion about this run only.
	if err := os.MkdirAll(filepath.Dir(traceFile), 0o755); err != nil {
		return nil, err
	}
	if err := os.Remove(traceFile); err != nil && !os.IsNotExist(err) {
		return nil, err
	}

	svr := zrpc.MustNewServer(conf, func(s *grpc.Server) {
		s.RegisterService(&greeterServiceDesc, &greetingService{})
	})
	return StarterGoZeroZRPC.NewServer(c, svr), nil
}

// The example declares its service by hand instead of generating it with
// goctl, so it needs no protoc step. The shape is the one generated code uses.
const (
	greeterServiceName = "example.v1.Greeter"
	greeterMethod      = "/" + greeterServiceName + "/Greet"
)

type greeterServer interface {
	Greet(ctx context.Context, req *wrapperspb.StringValue) (*wrapperspb.StringValue, error)
}

type greetingService struct{}

// Greet answers "Hi, <name>"; an empty name is a bad request, the native gRPC
// way a business failure reaches the caller. The middleware records the status
// code, so the failure is visible in both metrics and traces.
func (greetingService) Greet(_ context.Context, req *wrapperspb.StringValue) (*wrapperspb.StringValue, error) {
	if req.GetValue() == "" {
		return nil, status.Error(codes.InvalidArgument, "name is required")
	}
	return wrapperspb.String("Hi, " + req.GetValue()), nil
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

func main() {
	gs.RunSmoke(func() {
		runTest()
	}, "curl 127.0.0.1:9103/metrics")
}

// runTest makes several calls — successful and failing — then reads each
// observation backend back.
func runTest() {
	cli := dial()
	defer func() { _ = cli.Conn().Close() }()

	// Two successful calls and one refused call. The request counts and the
	// code label come from these calls; the readiness probes dial makes are
	// calls too, which is fine: the assertions are "at least".
	for i := 0; i < 2; i++ {
		if got := callGreet(cli, "Go-Spring"); got.GetValue() != "Hi, Go-Spring" {
			fail("Greet: got %q, want %q", got.GetValue(), "Hi, Go-Spring")
		}
	}
	if _, err := callGreetErr(cli, ""); status.Code(err) != codes.InvalidArgument {
		fail("Greet(empty): got %v, want codes.InvalidArgument", err)
	}

	checkMetrics()
	checkTraces()
}

// dial returns a zrpc client with the tracing and prometheus middlewares on.
// The client's middlewares are zero-valued booleans when the conf is built as
// a struct literal, so they are switched on explicitly.
func dial() zrpc.Client {
	start := time.Now()
	for {
		cli, err := zrpc.NewClient(zrpc.RpcClientConf{
			Endpoints: []string{serverAddr},
			Timeout:   2000,
			NonBlock:  true,
			Middlewares: zrpc.ClientMiddlewaresConf{
				Trace:      true,
				Prometheus: true,
			},
		})
		if err == nil {
			// The listener may not be ready yet; a successful call is the
			// readiness signal.
			_, err = callGreetErr(cli, "ready")
			if err == nil {
				return cli
			}
			_ = cli.Conn().Close()
		}
		if time.Since(start) > 5*time.Second {
			fail("dial %s: %v", serverAddr, err)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func callGreet(cli zrpc.Client, name string) *wrapperspb.StringValue {
	resp, err := callGreetErr(cli, name)
	if err != nil {
		fail("call %s: %v", greeterMethod, err)
	}
	return resp
}

func callGreetErr(cli zrpc.Client, name string) (*wrapperspb.StringValue, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	resp := new(wrapperspb.StringValue)
	err := cli.Conn().Invoke(ctx, greeterMethod, wrapperspb.String(name), resp)
	return resp, err
}

// checkMetrics scrapes the prometheus agent. The zrpc prometheus middleware
// records <namespace>_<subsystem>_<name>: rpc_server_requests_code_total and
// rpc_client_requests_code_total, labelled by method and status code. Both
// sides run in this process, so one call is counted twice.
func checkMetrics() {
	url := "http://" + metricsAddr + metricsPath
	for start := time.Now(); ; {
		body, err := getBody(url)
		if err == nil {
			var missing []string
			for _, want := range []string{
				`rpc_server_requests_code_total{`,
				`rpc_client_requests_code_total{`,
				`method="` + greeterMethod + `"`,
				`code="0"`, // codes.OK
				`code="3"`, // codes.InvalidArgument
			} {
				if !strings.Contains(body, want) {
					missing = append(missing, want)
				}
			}
			if len(missing) == 0 {
				fmt.Println("prometheus: server and client calls counted with both status codes")
				return
			}
			err = fmt.Errorf("missing %v", missing)
		}
		if time.Since(start) > 10*time.Second {
			fail("metrics: %s: %v", url, err)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// spanRecord is the subset of the stdout exporter's JSON that this example
// asserts. core/trace names both the client and the server span after the gRPC
// method, without the leading slash; SpanKind is 2 (server) or 3 (client).
type spanRecord struct {
	Name        string `json:"Name"`
	SpanContext struct {
		TraceID string `json:"TraceID"`
	} `json:"SpanContext"`
	SpanKind int `json:"SpanKind"`
	Status   struct {
		Code string `json:"Code"`
	} `json:"Status"`
}

// checkTraces waits for the batcher to flush and asserts that one trace holds a
// client span and a server span, and that the refused call is flagged as an
// error. WithBatcher flushes every 5s by default, so the file can lag the call.
func checkTraces() {
	for start := time.Now(); ; {
		body, err := os.ReadFile(traceFile)
		if err == nil {
			if ok, why := checkSpans(string(body)); ok {
				fmt.Println("tracing: one trace holds a client and a server span; the refused call is an error")
				return
			} else {
				err = fmt.Errorf("%s", why)
			}
		}
		if time.Since(start) > 15*time.Second {
			fail("tracing: %s: %v", traceFile, err)
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// checkSpans reports whether the JSON lines hold what the example expects and
// why not otherwise.
func checkSpans(body string) (bool, string) {
	clientByTrace := make(map[string]bool)
	serverByTrace := make(map[string]bool)
	errorByTrace := make(map[string]bool)

	for _, line := range strings.Split(body, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var s spanRecord
		if err := json.Unmarshal([]byte(line), &s); err != nil {
			return false, "cannot parse a span line: " + err.Error()
		}
		if s.Name != greeterServiceName+"/Greet" || s.SpanContext.TraceID == "" {
			continue
		}
		switch s.SpanKind {
		case 2: // trace.SpanKindServer
			serverByTrace[s.SpanContext.TraceID] = true
		case 3: // trace.SpanKindClient
			clientByTrace[s.SpanContext.TraceID] = true
		}
		if s.Status.Code == "Error" { // codes.Error
			errorByTrace[s.SpanContext.TraceID] = true
		}
	}

	for id := range clientByTrace {
		if serverByTrace[id] && errorByTrace[id] {
			return true, ""
		}
	}
	return false, fmt.Sprintf("no trace has a client span, a server span and an error (clients=%d servers=%d errors=%d)",
		len(clientByTrace), len(serverByTrace), len(errorByTrace))
}

func getBody(url string) (string, error) {
	resp, err := http.Get(url) //nolint:gosec // the example dials its own agent
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}
	return string(body), nil
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "FAIL: "+format+"\n", args...)
	os.Exit(1)
}

// init sets the working directory to the directory where this source file
// resides, so the configuration and the trace file are found next to it. A
// binary built elsewhere keeps its working directory.
func init() {
	_, filename, _, ok := runtime.Caller(0)
	if ok {
		_ = os.Chdir(filepath.Dir(filename))
	}
}
