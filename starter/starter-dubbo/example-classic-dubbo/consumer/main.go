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
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"time"

	dubbo "dubbo.apache.org/dubbo-go/v3"
	"dubbo.apache.org/dubbo-go/v3/client"
	_ "dubbo.apache.org/dubbo-go/v3/imports"
	"dubbo.apache.org/dubbo-go/v3/metrics"
	"dubbo.apache.org/dubbo-go/v3/otel/trace"
	"dubbo.apache.org/dubbo-go/v3/registry"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	greet "go-spring.org/starter-dubbo/example-classic-dubbo/idl"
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

// ── Business bean ────────────────────────────────────────────────────────────

// Consumer calls the GreetService discovered through the registry. It owns its
// dubbo-go client: NewConsumer builds the native instance pointed at etcd,
// dials the typed *GreetService stub once and every call reuses it - the same
// layering real apps use: a business bean depends on the typed RPC stub, the
// stub depends on the client.
type Consumer struct {
	Svc *GreetService
}

// NewConsumer builds the consumer's dubbo-go client natively. The application
// name is its identity in etcd; metrics (:9091) and OTel tracing are instance
// options just like on the provider, only with the consumer's own port. The
// reference resolves the GreetService interface from etcd; like the old starter default
// it checks for providers, so an empty registry fails here instead of on the
// first call.
func NewConsumer() (*Consumer, error) {
	ins, err := dubbo.NewInstance(
		dubbo.WithName("dubbo-demo"),
		dubbo.WithRegistry(registry.WithEtcdV3(), registry.WithAddress("127.0.0.1:2379")),
		dubbo.WithMetrics(metrics.WithEnabled(), metrics.WithPrometheus(), metrics.WithPrometheusExporterEnabled(),
			metrics.WithPort(9091), metrics.WithPath("/metrics")),
		dubbo.WithTracing(trace.WithEnabled(), trace.WithOtlpHttpExporter(), trace.WithEndpoint("127.0.0.1:4318"),
			trace.WithInsecure(), trace.WithW3cPropagator(), trace.WithAlwaysMode(), trace.WithRatio(1.0)),
	)
	if err != nil {
		return nil, err
	}
	cli, err := ins.NewClient(client.WithClientProtocolDubbo())
	if err != nil {
		return nil, err
	}
	// Reference tuning: 3s per call, 2 retries on a round-robin failover cluster.
	svc, err := NewGreetService(cli, client.WithRequestTimeout(3*time.Second), client.WithRetries(2), client.WithCluster("failover"), client.WithLoadBalance("roundrobin"))
	if err != nil {
		return nil, err
	}
	return &Consumer{Svc: svc}, nil
}

// Greet invokes the Greet RPC through the typed stub. The stub was built once
// (Dial happened in NewConsumer), so every call reuses the same connection —
// no per-call Dial.
func (c *Consumer) Greet(ctx context.Context, name string) (string, error) {
	resp, err := c.Svc.Greet(ctx, name)
	if err != nil {
		return "", err
	}
	return resp, nil
}

// Run runs once after all beans are wired, which is when the dubbo-go client
// and the typed stub exist. The check itself still runs in the background: on
// success it stops the process with SIGTERM, and that needs the signal handler
// gs installs only after startup completes.
func (c *Consumer) Run(ctx context.Context) error {
	go func() {
		time.Sleep(time.Millisecond * 500)
		runTest(c)
	}()
	return nil
}

func main() {
	// Exporting Consumer as a gs.Runner makes its Run the one-shot check's
	// entry point: gs calls it after every bean is wired, so the client
	// exists when the check starts.
	gs.Provide(NewConsumer).As[gs.Runner]()

	// The consumer runs server-less: no HTTP server (disabled in
	// consumer/conf/app.properties) and no Dubbo server (no spring.dubbo.server.* entry),
	// so gs.Run() simply blocks until runTest sends SIGTERM.
	gs.Run()
}

// greetCalls is how many RPCs runTest issues. A single call is enough to prove
// wiring, but it leaves the observability backends nearly empty (one span, one
// log line, a counter of 1). Issuing a batch gives Prometheus a counter worth
// graphing, Jaeger a handful of traces to browse, and Loki several structured
// log lines to query — so the manual verification steps in the README show real
// data, not a lone sample.
const greetCalls = 20

// runTest exercises the Greet RPC end-to-end and asserts on the echoed value.
// It first makes the canonical call (whose printed line scripts/smoke-test.sh greps for),
// then a batch of further calls to populate the observability stack. On any
// failure it exits(1); on success it sends SIGTERM so gs.Run() shuts down
// cleanly, making the process exit code the smoke-test result for scripts/smoke-test.sh.
func runTest(c *Consumer) {
	ctx := context.Background()

	// Canonical call: deterministic payload the provider echoes back. scripts/smoke-test.sh
	// asserts on the printed line below, so keep its wording stable.
	want := "Hello, Dubbo-Go!"
	resp, err := c.Greet(ctx, want)
	if err != nil {
		log.Error(ctx, log.TagAppDef, err, "error calling greet", log.String("method", greet.MethodGreet))
		os.Exit(1)
	}
	fmt.Println("Response from discovered provider:", resp)
	if resp != want {
		log.Error(ctx, log.TagAppDef, fmt.Errorf("unexpected greet body: %q", resp), "unexpected greet body")
		os.Exit(1)
	}

	// Batch of additional calls to give the observability backends real volume.
	// Each call is a fresh trace (span "Greet"), bumps the provider's request
	// counters, and emits a structured INFO log line that Promtail ships to Loki.
	for i := 1; i <= greetCalls; i++ {
		name := fmt.Sprintf("Dubbo-Go caller #%d", i)
		got, err := c.Greet(ctx, name)
		if err != nil {
			log.Error(ctx, log.TagAppDef, err, "error on greet", log.Int("i", i))
			os.Exit(1)
		}
		if got != name {
			log.Error(ctx, log.TagAppDef, fmt.Errorf("greet #%d echoed %q, want %q", i, got, name), "greet echoed mismatch", log.Int("i", i), log.String("got", got), log.String("want", name))
			os.Exit(1)
		}
		log.Info(ctx, log.TagAppDef, "greet ok", log.Int("i", i), log.String("body", got))
	}
	fmt.Printf("Sent %d greetings (1 canonical + %d batch)\n", greetCalls+1, greetCalls)

	syscall.Kill(os.Getpid(), syscall.SIGTERM)
}

// init sets the working directory of the application to the directory
// where this source file resides.
// This ensures that any relative file operations are based on the source file location,
// not the process launch path.
func init() {
	var execDir string
	_, filename, _, ok := runtime.Caller(0)
	if ok {
		execDir = filepath.Dir(filename)
	}
	err := os.Chdir(execDir)
	if err != nil {
		panic(err)
	}
	workDir, err := os.Getwd()
	if err != nil {
		panic(err)
	}
	fmt.Println(workDir)
}
