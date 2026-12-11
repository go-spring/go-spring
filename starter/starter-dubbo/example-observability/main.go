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

// Command example is starter-dubbo's observability example. A REPLACE driver
// appends dubbo-go's native metrics and tracing options to Config, and the
// example reads both observations back: RPC counters through the Prometheus
// endpoint the metrics exporter serves, spans through the stdout trace
// exporter. The app self-asserts the metrics inside the process; check.sh
// asserts the flushed span output after exit, because a span is only complete
// once the batch exporter shuts down.
//
// No registry is involved: the smoke client dials the server directly. No
// external service is needed.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	dubbo "dubbo.apache.org/dubbo-go/v3"
	"dubbo.apache.org/dubbo-go/v3/client"
	"dubbo.apache.org/dubbo-go/v3/common/extension"
	"dubbo.apache.org/dubbo-go/v3/metrics"
	"dubbo.apache.org/dubbo-go/v3/otel/trace"
	"dubbo.apache.org/dubbo-go/v3/protocol/triple/triple_protocol"
	"go-spring.org/spring/gs"
	StarterDubbo "go-spring.org/starter-dubbo"
	greet "go-spring.org/starter-dubbo/example-observability/idl/proto"
)

func init() {
	// The observability driver replaces the bundled DefaultDriver, so the
	// configured entry names it.
	gs.Provide(func() StarterDubbo.Driver { return observeDriver{} }).Name("dubboObserveDriver").Caller(1)
}

// observeDriver is the REPLACE shape: it builds the instance from Config and
// appends the native options the Config does not cover — here metrics and
// tracing — then registers the service on the server it produced.
type observeDriver struct{}

func (observeDriver) CreateServer(_ context.Context, name string, c StarterDubbo.Config) (*StarterDubbo.Server, error) {
	opts, err := c.InstanceOptions()
	if err != nil {
		return nil, err
	}
	opts = append(opts,
		// The metrics filter is added automatically on both sides when metrics
		// are enabled; the Prometheus exporter serves /metrics on its own port.
		dubbo.WithMetrics(
			metrics.WithEnabled(),
			metrics.WithPrometheus(),
			metrics.WithPrometheusExporterEnabled(),
			metrics.WithPort(metricsPort),
		),
		// The trace filters are added automatically on both sides when tracing
		// is enabled. stdout writes one span per completed exported span, and
		// always mode keeps every call regardless of sampling.
		dubbo.WithTracing(
			trace.WithEnabled(),
			trace.WithStdoutExporter(),
			trace.WithAlwaysMode(),
			trace.WithW3cPropagator(),
		),
	)
	ins, err := dubbo.NewInstance(opts...)
	if err != nil {
		return nil, err
	}
	svr, err := ins.NewServer()
	if err != nil {
		return nil, err
	}
	if err := greet.RegisterGreetServiceHandler(svr, &GreetProvider{}); err != nil {
		return nil, err
	}
	return StarterDubbo.NewServer(c, svr), nil
}

// GreetProvider implements the GreetServiceHandler generated from greet.proto.
type GreetProvider struct{}

// Greet answers "refuse" with a plain error, which dubbo-go turns into a
// Triple business error (code 17); the failed counter is what proves the
// error path reached the metrics filter.
func (p *GreetProvider) Greet(_ context.Context, req *greet.GreetRequest) (*greet.GreetResponse, error) {
	if req.Name == "refuse" {
		return nil, errors.New("greeting refused")
	}
	return &greet.GreetResponse{Greeting: "Hello, " + req.Name + "!"}, nil
}

const (
	serverAddr  = "127.0.0.1:20010"
	metricsPort = 9091
	metricsURL  = "http://127.0.0.1:9091/metrics"
)

func main() {
	gs.RunSmoke(func() {
		runTest()
	}, "Follow the README commands in another terminal.")
}

// runTest makes four calls — three succeeding, one refused — then asserts the
// RPC metrics the filters recorded, and flushes the trace exporter so
// check.sh can assert the span output after the process exits.
func runTest() {
	ctx := context.Background()
	svc := dial()

	// The first call retries until the server answers, so the smoke test does
	// not depend on a fixed startup sleep.
	call(svc, ctx, &greet.GreetRequest{Name: "Go-Spring"})
	call(svc, ctx, &greet.GreetRequest{Name: "again"})
	call(svc, ctx, &greet.GreetRequest{Name: "once more"})

	// A plain handler error reaches the caller as a Triple business error.
	if _, err := svc.Greet(ctx, &greet.GreetRequest{Name: "refuse"}); err == nil {
		fail("refuse: got nil error, want a business error")
	} else if code := triple_protocol.CodeOf(err); code != triple_protocol.CodeBizError {
		fail("refuse: got code %d, want %d (BizError): %v", code, triple_protocol.CodeBizError, err)
	}
	fmt.Println("calls: three succeeded, one was refused")

	// The metrics collector consumes a channel asynchronously, so scrape until
	// the counters appear.
	body := waitMetrics(5 * time.Second)
	if strings.TrimSpace(body) == "" {
		fail("metrics: %s returned an empty body", metricsURL)
	}
	for _, want := range []string{
		"dubbo_provider_requests_total",
		"dubbo_provider_requests_succeed_total",
		"dubbo_provider_requests_failed_total",
		"dubbo_consumer_requests_total",
		`interface="greet.GreetService"`,
	} {
		if !strings.Contains(body, want) {
			fail("metrics: %s does not contain %s\n%s", metricsURL, want, body)
		}
	}
	fmt.Println("metrics: provider and consumer counters carry the Greet calls and the refused call")

	// The stdout exporter batches spans. Shut the provider down before the
	// process exits so every span is written; check.sh then asserts the span
	// name in this process's output.
	extension.GetTraceShutdownCallback()()
	fmt.Println("tracing: stdout exporter flushed the client and server spans")

	// The marker check.sh greps: a green exit alone would also cover a process
	// that shut down before the assertions ran.
	fmt.Println("SMOKE OK")
}

// dial creates a direct client for serverAddr and the greet service on it.
// The client is built outside the instance, so it needs its own metrics and
// tracing switches; the filters they add use the instance's exporters.
func dial() greet.GreetService {
	cli, err := client.NewClient(
		client.WithClientURL(serverAddr),
		client.SetClientMetrics(metrics.NewOptions(metrics.WithEnabled()).Metrics),
		client.SetClientOtel(trace.NewOptions(
			trace.WithEnabled(),
			trace.WithStdoutExporter(),
			trace.WithAlwaysMode(),
			trace.WithW3cPropagator(),
		).Otel),
	)
	if err != nil {
		fail("create client for %s: %v", serverAddr, err)
	}
	svc, err := greet.NewGreetService(cli)
	if err != nil {
		fail("create greet service for %s: %v", serverAddr, err)
	}
	return svc
}

// call retries until the server answers, bounded to 5s.
func call(svc greet.GreetService, ctx context.Context, req *greet.GreetRequest) *greet.GreetResponse {
	start := time.Now()
	for {
		rsp, err := svc.Greet(ctx, req)
		if err == nil {
			return rsp
		}
		if time.Since(start) > 5*time.Second {
			fail("call %q: %v", req.Name, err)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// waitMetrics scrapes metricsURL until its body holds the RPC counters or the
// deadline passes; the last body is returned either way for the caller to
// assert against.
func waitMetrics(timeout time.Duration) string {
	start := time.Now()
	var body string
	var err error
	for {
		body, err = getBody(metricsURL)
		if err == nil && strings.Contains(body, "dubbo_provider_requests_total") {
			return body
		}
		if time.Since(start) > timeout {
			if err != nil {
				fail("GET %s: %v", metricsURL, err)
			}
			return body
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// getBody does GET on url and returns the response body.
func getBody(url string) (string, error) {
	resp, err := http.Get(url) //nolint:gosec // the example dials its own endpoint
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

// init sets the working directory of the application to the directory where
// this source file resides, so relative config loading works from any cwd.
func init() {
	_, filename, _, ok := runtime.Caller(0)
	if ok {
		if err := os.Chdir(filepath.Dir(filename)); err != nil {
			panic(err)
		}
	}
}
