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
	greet "go-spring.org/starter-dubbo/examples/classic-dubbo/idl"
)

// ── Typed stub (hand-written; not code-generated) ────────────────────────────
//
// For non-Triple protocols there is no code generator, so the typed wrapper
// lives here in the application. It wraps the raw *client.Client, Dial-ing
// once at construction time and reusing the same connection for every call,
// and exposes the same constructor shape as a Triple-generated NewXxxService.

// GreetService is a typed wrapper around a Dubbo client connection for the
// GreetService. The business bean depends on *GreetService instead of the raw
// *client.Client.
type GreetService struct {
	conn *client.Connection
}

// Greet calls the remote Greet RPC.
func (s *GreetService) Greet(ctx context.Context, name string) (string, error) {
	var resp string
	if err := s.conn.CallUnary(ctx, []any{name}, &resp, greet.MethodGreet); err != nil {
		return "", err
	}
	return resp, nil
}

// NewGreetService constructs a *GreetService from a *client.Client. The
// signature matches a Triple-generated constructor. It Dials the interface
// once at construction time; every call reuses the same connection.
func NewGreetService(cli *client.Client, opts ...client.ReferenceOption) (*GreetService, error) {
	conn, err := cli.Dial(greet.GreetServiceInterface, opts...)
	if err != nil {
		return nil, err
	}
	return &GreetService{conn: conn}, nil
}

func main() {
	// The starter's *client.Client is autowired; the wrapper adds the reference
	// tuning this example demonstrates: 3s per call, 2 retries on a round-robin
	// failover cluster. The dubbo protocol comes from consumer.protocol in the
	// native file.
	gs.Provide(func(cli *client.Client) (*GreetService, error) {
		return NewGreetService(cli,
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
	Svc *GreetService `autowire:""`
}) {

	// Canonical call: deterministic payload the provider echoes back.
	// scripts/smoke-test.sh asserts on the printed line below, so keep its
	// wording stable. The registry hands the provider's address over
	// asynchronously, so the call is retried instead of raced.
	want := "Hello, Dubbo-Go!"
	var resp string
	smoke.Retry(func() error {
		var err error
		resp, err = ts.Svc.Greet(ctx, want)
		return err
	}, 30*time.Second, "greet "+want)
	fmt.Println("Response from discovered provider:", resp)
	if resp != want {
		smoke.Fail("greet: got %q want %q", resp, want)
	}

	// Batch of additional calls to give the observability backends real volume.
	// Each call is a fresh trace (span "Greet"), bumps the provider's request
	// counters, and emits a structured INFO log line that Promtail ships to Loki.
	for i := 1; i <= greetCalls; i++ {
		name := fmt.Sprintf("Dubbo-Go caller #%d", i)
		got, err := ts.Svc.Greet(ctx, name)
		if err != nil {
			smoke.Fail("greet #%d: %v", i, err)
		}
		if got != name {
			smoke.Fail("greet #%d: got %q want %q", i, got, name)
		}
		log.Info(ctx, log.TagAppDef, "greet ok", log.Int("i", i), log.String("body", got))
	}
	fmt.Printf("Sent %d greetings (1 canonical + %d batch)\n", greetCalls+1, greetCalls)
}
