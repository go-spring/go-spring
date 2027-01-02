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

// Command examples/observability is the go-zero/zrpc observability example.
// The config file switches on the two agents that ship with go-zero: the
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
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/zeromicro/go-zero/zrpc"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/cloud/smoke"
	"go-spring.org/cloud/smoke/telemetry"
	"go-spring.org/spring/gs"
	StarterGoZeroZRPC "go-spring.org/starter-go-zero/zrpc"
	"go-spring.org/starter-go-zero/zrpc/helloworld"
	"go-spring.org/stdlib/errutil"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/wrapperspb"
)

const (
	// metricsAddr and metricsPath mirror the process-wide go-zero prometheus
	// agent in conf/greet.yaml, go-zero's own configuration rather than a
	// Go-Spring key. It serves on its own port, not on the gRPC listener.
	metricsAddr = "127.0.0.1:9103"
	metricsPath = "/metrics"
	// traceFile is the file batcher's endpoint. core/trace treats Endpoint as
	// a file path for Batcher="file" and appends JSON spans to it.
	traceFile = "traces/traces.json"
)

func init() {
	// The native config file owns the Prometheus/Telemetry blocks and the
	// middleware switches; zrpc starts both agents in RpcServerConf.SetUp.
	// The Server bean only prepares the file the tracing agent writes to,
	// because the exporter creates the file but not its directory, and a
	// rerun must not see the previous run's spans. It registers the stateless
	// service.
	gs.Provide(func() StarterGoZeroZRPC.Server { return apiServer{} }).Name("go-zero-zrpc")
}

// apiServer prepares the trace file and registers the stateless service on a
// server built by NewInstance.
type apiServer struct{}

func (apiServer) Build(_ context.Context, _ string, config StarterGoZeroZRPC.Config, _ *inbound.Runtime) (*StarterGoZeroZRPC.Instance, error) {
	if err := os.MkdirAll(filepath.Dir(traceFile), 0o755); err != nil {
		return nil, err
	}
	if err := os.Remove(traceFile); err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	register := func(_ string, s *grpc.Server) error {
		helloworld.Register(s, &greetingService{})
		return nil
	}
	return StarterGoZeroZRPC.NewInstance(config, nil, register)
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

func main() {
	smoke.Run(runTest)
}

// runTest makes several calls — successful and failing — then reads each
// observation backend back.
//
// The parameter is what the self-test is given: the address the
// spring.go-zero-zrpc entry listens on.
func runTest(ctx context.Context, ts *struct {
	Addr string `value:"${spring.go-zero-zrpc.addr}"`
}) {
	cli := dial(ctx, ts.Addr)
	defer func() { _ = cli.Conn().Close() }()

	// Two successful calls and one refused call. The request counts and the
	// code label come from these calls; the readiness probes dial makes are
	// calls too, which is fine: the assertions are "at least".
	for i := 0; i < 2; i++ {
		if got := callGreet(ctx, cli, "Go-Spring"); got.GetValue() != "Hi, Go-Spring" {
			smoke.Fail("Greet: got %q, want %q", got.GetValue(), "Hi, Go-Spring")
		}
	}
	if _, err := callGreetErr(ctx, cli, ""); status.Code(err) != codes.InvalidArgument {
		smoke.Fail("Greet(empty): got %v, want codes.InvalidArgument", err)
	}

	checkMetrics()
	checkTraces()
}

// dial returns a zrpc client with the tracing and prometheus middlewares on.
// The client's middlewares are zero-valued booleans when the conf is built as
// a struct literal, so they are switched on explicitly.
func dial(ctx context.Context, addr string) zrpc.Client {
	var cli zrpc.Client
	smoke.Retry(func() error {
		var err error
		cli, err = zrpc.NewClient(zrpc.RpcClientConf{
			Endpoints: []string{addr},
			Timeout:   2000,
			NonBlock:  true,
			Middlewares: zrpc.ClientMiddlewaresConf{
				Trace:      true,
				Prometheus: true,
			},
		})
		if err != nil {
			return err
		}
		// The listener may not be ready yet; a successful call is the
		// readiness signal.
		if _, err = callGreetErr(ctx, cli, "ready"); err != nil {
			_ = cli.Conn().Close()
			return err
		}
		return nil
	}, 5*time.Second, "dial "+addr)
	return cli
}

func callGreet(ctx context.Context, cli zrpc.Client, name string) *wrapperspb.StringValue {
	resp, err := callGreetErr(ctx, cli, name)
	if err != nil {
		smoke.Fail("call %s: %v", helloworld.Method, err)
	}
	return resp
}

func callGreetErr(ctx context.Context, cli zrpc.Client, name string) (*wrapperspb.StringValue, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	return helloworld.Greet(ctx, cli.Conn(), name, nil)
}

// checkMetrics scrapes the prometheus agent. The zrpc prometheus middleware
// records <namespace>_<subsystem>_<name>: rpc_server_requests_code_total and
// rpc_client_requests_code_total, labelled by method and status code. Both
// sides run in this process, so one call is counted twice.
func checkMetrics() {
	url := "http://" + metricsAddr + metricsPath
	if err := telemetry.AssertMetrics(url, "rpc_server_requests_code_total"); err != nil {
		smoke.Fail("metrics: %v", err)
	}
	body := smoke.Get(url).Body
	for _, want := range []string{
		`rpc_client_requests_code_total{`,
		`method="` + helloworld.Method + `"`,
		`code="0"`, // codes.OK
		`code="3"`, // codes.InvalidArgument
	} {
		if !strings.Contains(body, want) {
			smoke.Fail("metrics: %s does not contain %s\n%s", url, want, body)
		}
	}
	fmt.Println("prometheus: server and client calls counted with both status codes")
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
	smoke.Retry(func() error {
		body, err := os.ReadFile(traceFile)
		if err != nil {
			return err
		}
		if ok, why := checkSpans(string(body)); !ok {
			return errutil.Explain(nil, "%s", why)
		}
		fmt.Println("tracing: one trace holds a client and a server span; the refused call is an error")
		return nil
	}, 15*time.Second, "tracing: "+traceFile)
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
		if s.Name != helloworld.ServiceName+"/Greet" || s.SpanContext.TraceID == "" {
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
