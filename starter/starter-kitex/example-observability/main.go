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

// Command example-observability shows a Kitex call observed two ways. The
// Driver passes the native options; the starter and the service code know
// nothing about either backend:
//
//   - metrics: kitex-contrib/monitor-prometheus registers a stats.Tracer on
//     the server through server.WithTracer and serves the Prometheus text
//     format itself on the address given to NewServerTracer.
//   - tracing: kitex-contrib/obs-opentelemetry installs the client and server
//     suites, which add the OpenTelemetry middleware and the meta handlers
//     that carry the span context over the wire. Spans are exported over OTLP
//     gRPC to Jaeger.
//
// The app makes a few calls, reads the metrics endpoint back, waits for Jaeger
// to index the trace and asserts both, exiting non-zero on failure.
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
	"strconv"
	"strings"
	"time"

	"github.com/cloudwego/kitex/client"
	"github.com/cloudwego/kitex/server"
	prometheus "github.com/kitex-contrib/monitor-prometheus"
	"github.com/kitex-contrib/obs-opentelemetry/provider"
	"github.com/kitex-contrib/obs-opentelemetry/tracing"
	"go-spring.org/spring/gs"
	StarterKitex "go-spring.org/starter-kitex"
	echo "go-spring.org/starter-kitex/example-observability/kitex_gen/echo"
	"go-spring.org/starter-kitex/example-observability/kitex_gen/echo/echoservice"
)

const (
	// addr and serviceName match conf/app.properties. The client talks to the
	// instance directly; no registry is involved.
	addr        = "127.0.0.1:8893"
	serviceName = "starter-kitex-example-observability"

	// metricsAddr is the address NewServerTracer serves the Prometheus text
	// format on; it starts an HTTP server of its own.
	metricsAddr = "127.0.0.1:9090"
	metricsPath = "/metrics"

	jaegerAddr = "http://127.0.0.1:16686"
	// serverSpanName is what the OpenTelemetry middleware names the server
	// span: <thrift namespace>.<service>/<method>.
	serverSpanName = "echo.EchoService/Echo"
)

func init() {
	gs.Provide(func() StarterKitex.Driver { return observabilityDriver{} }).Name("kitexObservabilityDriver").Caller(1)
}

// EchoServiceImpl implements the thrift-generated EchoService.
type EchoServiceImpl struct{}

// Echo answers with a greeting. Observability is installed around the
// handler, not inside it.
func (s *EchoServiceImpl) Echo(ctx context.Context, req *echo.EchoRequest) (*echo.EchoResponse, error) {
	return &echo.EchoResponse{Message: "Hello, " + req.Message}, nil
}

// observabilityDriver is the REPLACE shape: it starts from the entry's
// config, adds the Prometheus server tracer and the OpenTelemetry suites, then
// builds the server and registers the service on it.
type observabilityDriver struct{}

// CreateServer builds the "observe" instance.
func (observabilityDriver) CreateServer(ctx context.Context, name string, c StarterKitex.Config) (*StarterKitex.Server, error) {
	opts, err := c.ServerOptions()
	if err != nil {
		return nil, err
	}
	opts = append(opts,
		// The tracer counts server calls and serves /metrics from its own
		// HTTP server. It MUST be created once per process: it registers its
		// path on http.DefaultServeMux.
		server.WithTracer(prometheus.NewServerTracer(metricsAddr, metricsPath, prometheus.WithEnableGoCollector(true))),
	)
	// The server suite adds the OpenTelemetry middleware and the TTHeader /
	// HTTP2 meta handlers that carry the span context; without them a client
	// span and a server span cannot be joined into one trace.
	opts = append(opts, tracing.NewServerSuite().Options()...)
	svr := server.NewServer(opts...)
	if err := echoservice.RegisterService(svr, &EchoServiceImpl{}); err != nil {
		return nil, err
	}
	return StarterKitex.NewServer(c, svr), nil
}

func main() {
	// The provider installs the global tracer provider the suites read when
	// they are constructed. The suite and the provider are separate: the
	// provider owns the exporter, the suites own the call hooks.
	otelProvider := provider.NewOpenTelemetryProvider(
		provider.WithServiceName(serviceName),
		provider.WithExportEndpoint(otlpAddr()),
		provider.WithEnableTracing(true),
		// The Prometheus tracer above already covers metrics. Leaving the
		// provider's OTLP metrics exporter off keeps the two independent.
		provider.WithEnableMetrics(false),
		provider.WithInsecure(),
	)
	defer func() { _ = otelProvider.Shutdown(context.Background()) }()

	gs.RunSmoke(runTest, "The observability server listens on "+addr+"; metrics on http://"+metricsAddr+metricsPath+", traces in Jaeger at "+jaegerAddr+".")
}

// otlpAddr returns the OTLP gRPC endpoint Jaeger's collector listens on.
func otlpAddr() string {
	if addr := os.Getenv("JAEGER_OTLP_ADDR"); addr != "" {
		return addr
	}
	return "127.0.0.1:4317"
}

// runTest makes a few calls, then reads both observation backends.
func runTest() {
	ctx := context.Background()
	clientOpts := []client.Option{client.WithHostPorts(addr)}
	// The client suite adds the middleware that starts the client span and
	// injects its context, plus the meta handlers the server side expects.
	clientOpts = append(clientOpts, tracing.NewClientSuite().Options()...)
	cli, err := echoservice.NewClient(serviceName, clientOpts...)
	if err != nil {
		fail("create client: %v", err)
	}

	// Kitex binds the listener inside Run, so the first calls can race the
	// server becoming ready.
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := cli.Echo(ctx, &echo.EchoRequest{Message: "warmup"}); err == nil {
			break
		} else if time.Now().After(deadline) {
			fail("call before the assertions: %v", err)
		}
		time.Sleep(20 * time.Millisecond)
	}

	// A few calls, so the counter's value is larger than the readiness call.
	for i := 0; i < 3; i++ {
		rsp, err := cli.Echo(ctx, &echo.EchoRequest{Message: "Go-Spring"})
		if err != nil {
			fail("call Echo: %v", err)
		}
		if want := "Hello, Go-Spring"; rsp.Message != want {
			fail("Echo: got %q want %q", rsp.Message, want)
		}
	}
	fmt.Println("calls: 3 Echo calls succeeded")

	// ---- metrics: the server tracer counted the calls ----
	body := getBody("http://" + metricsAddr + metricsPath)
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
			fail("metrics: %s does not contain %q", metricsAddr+metricsPath, want)
		}
	}
	if got := throughput(body); got < 4 {
		fail("metrics: kitex_server_throughput counted %d successful calls, want at least 4", got)
	}
	fmt.Printf("metrics: kitex_server_throughput counted %d successful calls\n", throughput(body))

	// ---- tracing: Jaeger indexed the server span of a call ----
	for start := time.Now(); ; {
		traces := getBody(jaegerAddr + "/api/traces?service=" + serviceName + "&limit=20")
		if ok, why := checkTraces(traces); ok {
			break
		} else if time.Since(start) > 30*time.Second {
			fail("jaeger: %s: %s", jaegerAddr, why)
		}
		time.Sleep(500 * time.Millisecond)
	}
	fmt.Println("jaeger: a trace holds the server span", serverSpanName)
}

// throughput returns the sum of the successful server throughput counters.
func throughput(body string) int64 {
	var total int64
	for _, line := range strings.Split(body, "\n") {
		if !strings.HasPrefix(line, "kitex_server_throughput{") || !strings.Contains(line, `status="succeed"`) {
			continue
		}
		i := strings.LastIndexByte(line, ' ')
		if i < 0 {
			continue
		}
		if v, err := strconv.ParseInt(line[i+1:], 10, 64); err == nil {
			total += v
		}
	}
	return total
}

// checkTraces reports whether the Jaeger response holds the server span the
// suites should have exported.
func checkTraces(body string) (bool, string) {
	var rsp struct {
		Data []struct {
			Spans []struct {
				OperationName string `json:"operationName"`
				Tags          []struct {
					Key   string
					Value any
				} `json:"tags"`
			} `json:"spans"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(body), &rsp); err != nil {
		return false, "cannot parse the response: " + err.Error()
	}
	if len(rsp.Data) == 0 {
		return false, "no trace indexed yet"
	}
	var names []string
	for _, t := range rsp.Data {
		for _, s := range t.Spans {
			names = append(names, s.OperationName)
			if s.OperationName != serverSpanName {
				continue
			}
			for _, tag := range s.Tags {
				if tag.Key == "span.kind" && tag.Value == "server" {
					return true, ""
				}
			}
		}
	}
	return false, fmt.Sprintf("no server span %q; spans seen: %s", serverSpanName, strings.Join(names, ", "))
}

// getBody does GET on url and returns the response body.
func getBody(url string) string {
	resp, err := http.Get(url) //nolint:gosec // the example dials its own backends
	if err != nil {
		fail("GET %s: %v", url, err)
	}
	body, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if err != nil {
		fail("GET %s: %v", url, err)
	}
	return string(body)
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "FAIL: "+format+"\n", args...)
	os.Exit(1)
}

// init sets the working directory of the application to the directory where
// this source file resides, so relative paths resolve the same however the
// binary is launched.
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
