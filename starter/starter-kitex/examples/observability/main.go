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

// Command examples/observability shows a Kitex call observed two ways. The
// Server bean passes the native options; the starter and the service code
// know nothing about either backend:
//
//   - metrics: kitex-contrib/monitor-prometheus registers a stats.Tracer on
//     the server through server.WithTracer and serves the Prometheus text
//     format itself on the address given to NewServerTracer.
//   - tracing: kitex-contrib/obs-opentelemetry installs the client and server
//     suites, which add the OpenTelemetry middleware and the meta handlers
//     that carry the span context over the wire. Spans are exported to stdout
//     through the standard OTel stdout exporter, so the example is
//     self-contained.
//
// The app makes a few calls, reads the metrics endpoint back, emits an access
// log line and exports the server span to stdout; check.sh asserts all three.
package main

import (
	"context"
	"fmt"
	"strings"

	"github.com/cloudwego/kitex/client"
	"github.com/cloudwego/kitex/server"
	prometheus "github.com/kitex-contrib/monitor-prometheus"
	"github.com/kitex-contrib/obs-opentelemetry/tracing"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/cloud/smoke"
	"go-spring.org/cloud/smoke/metrics"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	StarterKitex "go-spring.org/starter-kitex"
	echo "go-spring.org/starter-kitex/examples/observability/kitex_gen/echo"
	"go-spring.org/starter-kitex/examples/observability/kitex_gen/echo/echoservice"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/exporters/stdout/stdouttrace"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

var accessTag = log.RegisterAppTag("kitex", "access")

const (
	// serviceName is the name the traces are exported under and the self-test
	// queries them by.
	serviceName = "starter-kitex-examples/observability"

	// metricsAddr is the address NewServerTracer serves the Prometheus text
	// format on; it starts an HTTP server of its own.
	metricsAddr = "127.0.0.1:9090"
	metricsPath = "/metrics"

	// serverSpanName is what the OpenTelemetry middleware names the server
	// span: <thrift namespace>.<service>/<method>.
	serverSpanName = "echo.EchoService/Echo"
)

func init() {
	gs.Provide(func() StarterKitex.Server { return apiServer{} }).Name("kitex")
}

// apiServer registers this example's services on a server built by NewInstance.
type apiServer struct{}

// Build passes the two observability suites as native options, then registers
// the service. The Prometheus tracer MUST be created once per process: it
// registers its path on http.DefaultServeMux. The server suite adds the
// OpenTelemetry middleware and the TTHeader / HTTP2 meta handlers that carry
// the span context; without them a client span and a server span cannot be
// joined into one trace.
func (apiServer) Build(ctx context.Context, name string, config StarterKitex.Config, _ *inbound.Runtime) (*StarterKitex.Instance, error) {
	opts := []server.Option{
		server.WithTracer(prometheus.NewServerTracer(metricsAddr, metricsPath, prometheus.WithEnableGoCollector(true))),
	}
	opts = append(opts, tracing.NewServerSuite().Options()...)
	instance, err := StarterKitex.NewInstance(config, opts...)
	if err != nil {
		return nil, err
	}
	return instance, echoservice.RegisterService(instance.Server, &EchoServiceImpl{})
}

// EchoServiceImpl implements the thrift-generated EchoService.
type EchoServiceImpl struct{}

// Echo answers with a greeting. Observability is installed around the
// handler, not inside it.
func (s *EchoServiceImpl) Echo(ctx context.Context, req *echo.EchoRequest) (*echo.EchoResponse, error) {
	log.Info(ctx, accessTag, "client call finished", log.String("method", "Echo"))
	return &echo.EchoResponse{Message: "Hello, " + req.Message}, nil
}

func main() {
	exp, err := stdouttrace.New(stdouttrace.WithPrettyPrint())
	if err != nil {
		panic(err)
	}
	tp := sdktrace.NewTracerProvider(sdktrace.WithSyncer(exp))
	otel.SetTracerProvider(tp)
	otel.SetTextMapPropagator(propagation.TraceContext{})
	defer func() { _ = tp.Shutdown(context.Background()) }()

	smoke.Run(runTest, "The observability server listens on spring.kitex.addr; metrics on http://"+metricsAddr+metricsPath+".")
}

// runTest makes a few calls, then reads both observation backends. It is
// given where to find this example's server and Jaeger.
func runTest(ctx context.Context, ts *struct {
	ServerAddr string `value:"${spring.kitex.addr}"`
}) {
	// The client talks to the instance directly; no registry is involved.
	clientOpts := []client.Option{client.WithHostPorts(ts.ServerAddr)}
	// The client suite adds the middleware that starts the client span and
	// injects its context, plus the meta handlers the server side expects.
	clientOpts = append(clientOpts, tracing.NewClientSuite().Options()...)
	cli, err := echoservice.NewClient(serviceName, clientOpts...)
	if err != nil {
		smoke.Fail("create client: %v", err)
	}

	if _, err := cli.Echo(ctx, &echo.EchoRequest{Message: "warmup"}); err != nil {
		smoke.Fail("call Echo(warmup): %v", err)
	}

	// A few calls, so the counter's value is larger than the readiness call.
	for i := 0; i < 3; i++ {
		rsp, err := cli.Echo(ctx, &echo.EchoRequest{Message: "Go-Spring"})
		if err != nil {
			smoke.Fail("call Echo: %v", err)
		}
		if want := "Hello, Go-Spring"; rsp.Message != want {
			smoke.Fail("Echo: got %q want %q", rsp.Message, want)
		}
	}
	fmt.Println("calls: 3 Echo calls succeeded")

	// ---- metrics: the server tracer counted the calls ----
	body := smoke.Get("http://" + metricsAddr + metricsPath).Body
	// Names come from monitor-prometheus' tracer.go: kitex_server_throughput
	// and kitex_server_latency_us, labelled caller/callee/method/status/retry.
	for _, want := range []string{
		"kitex_server_throughput{",
		`method="Echo"`,
		`status="succeed"`,
		"kitex_server_latency_us_bucket{",
		"go_goroutines",
	} {
		if !strings.Contains(body, want) {
			smoke.Fail("metrics: %s does not contain %q", metricsAddr+metricsPath, want)
		}
	}
	got := int64(metrics.Sum(body, "kitex_server_throughput", map[string]string{"status": "succeed"}))
	if got < 4 {
		smoke.Fail("metrics: kitex_server_throughput counted %d successful calls, want at least 4", got)
	}
	fmt.Printf("metrics: kitex_server_throughput counted %d successful calls\n", got)

	fmt.Println("tracing: server span exported to stdout; access log line emitted")
}
