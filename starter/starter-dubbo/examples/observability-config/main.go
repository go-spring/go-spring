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
	"time"

	"dubbo.apache.org/dubbo-go/v3/client"
	"dubbo.apache.org/dubbo-go/v3/common/extension"
	"dubbo.apache.org/dubbo-go/v3/protocol/triple/triple_protocol"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/cloud/smoke"
	"go-spring.org/cloud/smoke/metrics"
	"go-spring.org/cloud/smoke/telemetry"
	"go-spring.org/spring/gs"
	StarterDubbo "go-spring.org/starter-dubbo"
	greet "go-spring.org/starter-dubbo/examples/observability-config/idl/proto"
)

func init() {
	// The starter registers no service: the Server bean named after the entry
	// registers the example's. Metrics and tracing come from conf/dubbogo.yaml, so this file
	// contains no instance option at all.
	gs.Provide(func(asm *StarterDubbo.Assembly) StarterDubbo.Server { return &apiServer{asm: asm} }).Name("observe")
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

// metricsURL matches metrics.port in conf/dubbogo.yaml.
const metricsURL = "http://127.0.0.1:9091/metrics"

func main() {
	smoke.Run(runTest, "Follow the README commands in another terminal.")
}

// runTest makes four calls — three succeeding, one refused — then asserts the
// RPC metrics the filters recorded, and flushes the trace exporter so
// check.sh can assert the span output after the process exits.
//
// It is given the starter's client bean and the address of the
// spring.dubbo.server.observe entry.
func runTest(ctx context.Context, ts *struct {
	Client     *client.Client `autowire:""`
	ServerAddr string         `value:"${spring.dubbo.server.observe.addr}"`
}) {
	// A direct reference for the entry's address on the starter's client. The
	// client is built on the instance, so it inherits the file's metrics and
	// tracing switches; the reference needs no observability options.
	svc, err := greet.NewGreetService(ts.Client, client.WithURL(ts.ServerAddr))
	if err != nil {
		smoke.Fail("create greet service for %s: %v", ts.ServerAddr, err)
	}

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

	// The metrics collector consumes a channel asynchronously, so wait until
	// a counter shows up, then read the page and assert on it.
	if err := telemetry.AssertMetrics(metricsURL, "dubbo_provider_requests_total"); err != nil {
		smoke.Fail("metrics: %v", err)
	}
	body := smoke.Get(metricsURL).Body
	for _, name := range []string{
		"dubbo_provider_requests_total",
		"dubbo_provider_requests_succeed_total",
		"dubbo_provider_requests_failed_total",
		"dubbo_consumer_requests_total",
	} {
		if !metrics.Has(body, name, nil) {
			smoke.Fail("metrics: %s does not expose %s\n%s", metricsURL, name, body)
		}
	}
	if !metrics.Has(body, "dubbo_provider_requests_total", map[string]string{"interface": "greet.GreetService"}) {
		smoke.Fail("metrics: provider requests carry no interface=\"greet.GreetService\" label\n%s", body)
	}
	fmt.Println("metrics: provider and consumer counters carry the Greet calls and the refused call")

	// The stdout exporter batches spans. Shut the provider down before the
	// process exits so every span is written; check.sh then asserts the span
	// name in this process's output.
	extension.GetTraceShutdownCallback()()
	fmt.Println("tracing: stdout exporter flushed the client and server spans")
}

// call retries until the server answers, bounded to 5s.
func call(svc greet.GreetService, ctx context.Context, req *greet.GreetRequest) *greet.GreetResponse {
	var rsp *greet.GreetResponse
	smoke.Retry(func() error {
		var err error
		rsp, err = svc.Greet(ctx, req)
		return err
	}, 5*time.Second, "call "+req.Name)
	return rsp
}
