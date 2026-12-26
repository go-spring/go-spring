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

package main

import (
	"context"
	"fmt"
	"time"

	"dubbo.apache.org/dubbo-go/v3/client"
	"go-spring.org/cloud/smoke"
	"go-spring.org/log"
	"go-spring.org/spring/gs"

	// The starter owns dubbo-go's plugins and provides the process-level
	// *client.Client built from conf/dubbogo.yaml.
	_ "go-spring.org/starter-dubbo"
	greet "go-spring.org/starter-dubbo/examples/observability-stack/idl"
)

func main() {
	// The starter's *client.Client is autowired; the wrapper adds the reference
	// tuning this example demonstrates: 3s per call, 2 retries on a round-robin
	// failover cluster.
	gs.Provide(func(cli *client.Client) (greet.GreetService, error) {
		return greet.NewGreetService(cli,
			client.WithRequestTimeout(3*time.Second),
			client.WithRetries(2),
			client.WithCluster("failover"),
			client.WithLoadBalance("roundrobin"))
	})

	smoke.Run(runTest, "Follow the README commands in another terminal.")
}

// greetCalls is how many RPCs runTest issues. A single call is enough to prove
// wiring, but it leaves the observability backends nearly empty (one span, one
// log line, a counter of 1). Issuing a batch gives Prometheus a counter worth
// graphing, Jaeger a handful of traces to browse, and Loki several structured
// log lines to query — so the manual verification steps in the README show real
// data, not a lone sample.
const greetCalls = 20

// runTest exercises the Greet RPC end-to-end and asserts on the echoed value.
// It first makes the canonical call (whose printed line scripts/smoke-test.sh
// greps for), then a batch of further calls to populate the observability stack.
// A failed assertion ends the process with a non-zero status; returning is what
// stops the application.
func runTest(ctx context.Context, ts *struct {
	Svc greet.GreetService `autowire:""`
}) {

	// Canonical call: deterministic payload the provider echoes back.
	// scripts/smoke-test.sh asserts on the printed line below, so keep its
	// wording stable. The registry hands the provider's address over
	// asynchronously, so the call is retried instead of raced.
	want := "Hello, Dubbo-Go!"
	var rsp *greet.GreetResponse
	smoke.Retry(func() error {
		var err error
		rsp, err = ts.Svc.Greet(ctx, &greet.GreetRequest{Name: want})
		return err
	}, 30*time.Second, "greet "+want)
	fmt.Println("Response from discovered provider:", rsp.Greeting)
	if rsp.Greeting != want {
		smoke.Fail("greet: got %q want %q", rsp.Greeting, want)
	}

	// Batch of additional calls to give the observability backends real volume.
	// Each call is a fresh trace (span "Greet"), bumps the provider's request
	// counters, and emits a structured INFO log line that Promtail ships to Loki.
	for i := 1; i <= greetCalls; i++ {
		name := fmt.Sprintf("Dubbo-Go caller #%d", i)
		rsp, err := ts.Svc.Greet(ctx, &greet.GreetRequest{Name: name})
		if err != nil {
			smoke.Fail("greet #%d: %v", i, err)
		}
		if rsp.Greeting != name {
			smoke.Fail("greet #%d: got %q want %q", i, rsp.Greeting, name)
		}
		log.Info(ctx, log.TagAppDef, "greet ok", log.Int("i", i), log.String("body", rsp.Greeting))
	}
	fmt.Printf("Sent %d greetings (1 canonical + %d batch)\n", greetCalls+1, greetCalls)
}
