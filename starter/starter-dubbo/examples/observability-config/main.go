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

// Command example is starter-dubbo's observability example. Metrics and
// tracing are configured entirely in the native conf/dubbogo.yaml, which
// spring.dubbo.global.config-file hands to the process-level instance; the
// example reads both observations back: RPC counters through the Prometheus
// endpoint the metrics exporter serves, spans through the stdout OTel trace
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

	"dubbo.apache.org/dubbo-go/v3/client"
	"dubbo.apache.org/dubbo-go/v3/common/extension"
	"dubbo.apache.org/dubbo-go/v3/protocol/triple/triple_protocol"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/smoke"
	StarterDubbo "go-spring.org/starter-dubbo"
	greet "go-spring.org/starter-dubbo/examples/observability-config/idl/proto"
)

// smokeClient is the starter's *client.Client, captured when the container
// wires the bean below. smoke.Main starts the check before wiring completes, so
// dialClient waits for it. Exporting the bean as a Rooter is what makes an
// otherwise uninjected bean get built at all.
var smokeClient *client.Client

type clientRef struct{}

func dialClient() *client.Client {
	start := time.Now()
	for smokeClient == nil {
		if time.Since(start) > 30*time.Second {
			smoke.Fail("starter client bean was never constructed")
		}
		time.Sleep(10 * time.Millisecond)
	}
	return smokeClient
}

func init() {
	// The starter registers no service: the Server bean named after the entry
	// registers the example's. Metrics and tracing come from conf/dubbogo.yaml, so this file
	// contains no instance option at all.
	gs.Provide(func(asm *StarterDubbo.Assembly) StarterDubbo.Server { return &apiServer{asm: asm} }).Name("observe")

	gs.Provide(func(cli *client.Client) *clientRef {
		smokeClient = cli
		return &clientRef{}
	}).As[gs.Rooter]()
}

// apiServer registers this example's services on a server built by
// Assembly.NewServer.
type apiServer struct {
	asm *StarterDubbo.Assembly
}

func (s *apiServer) Build(ctx context.Context, name string, config StarterDubbo.ServerConfig, _ *inbound.Runtime) (*StarterDubbo.Instance, error) {
	instance, err := s.asm.NewServer(name, config)
	if err != nil {
		return nil, err
	}
	n := instance.Native
	if err := greet.RegisterGreetServiceHandler(n, &GreetProvider{}); err != nil {
		return nil, err
	}
	return instance, nil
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
	serverAddr = "127.0.0.1:20010"
	// metricsURL matches metrics.port in conf/dubbogo.yaml.
	metricsURL = "http://127.0.0.1:9091/metrics"
)

func main() {
	smoke.Main(func() {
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
		smoke.Fail("refuse: got nil error, want a business error")
	} else if code := triple_protocol.CodeOf(err); code != triple_protocol.CodeBizError {
		smoke.Fail("refuse: got code %d, want %d (BizError): %v", code, triple_protocol.CodeBizError, err)
	}
	fmt.Println("calls: three succeeded, one was refused")

	// The metrics collector consumes a channel asynchronously, so scrape until
	// the counters appear.
	body := waitMetrics(5 * time.Second)
	if strings.TrimSpace(body) == "" {
		smoke.Fail("metrics: %s returned an empty body", metricsURL)
	}
	for _, want := range []string{
		"dubbo_provider_requests_total",
		"dubbo_provider_requests_succeed_total",
		"dubbo_provider_requests_failed_total",
		"dubbo_consumer_requests_total",
		`interface="greet.GreetService"`,
	} {
		if !strings.Contains(body, want) {
			smoke.Fail("metrics: %s does not contain %s\n%s", metricsURL, want, body)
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

// dial creates a direct reference for serverAddr on the starter's client. The
// client is built on the instance, so it inherits the file's metrics and
// tracing switches; the reference needs no observability options.
func dial() greet.GreetService {
	svc, err := greet.NewGreetService(dialClient(), client.WithURL(serverAddr))
	if err != nil {
		smoke.Fail("create greet service for %s: %v", serverAddr, err)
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
			smoke.Fail("call %q: %v", req.Name, err)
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
				smoke.Fail("GET %s: %v", metricsURL, err)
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
