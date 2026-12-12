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
	"dubbo.apache.org/dubbo-go/v3/global"
	_ "dubbo.apache.org/dubbo-go/v3/imports"
	"dubbo.apache.org/dubbo-go/v3/metrics"
	"dubbo.apache.org/dubbo-go/v3/otel/trace"
	"dubbo.apache.org/dubbo-go/v3/protocol/rest/config"
	"dubbo.apache.org/dubbo-go/v3/registry"
	"go-spring.org/spring/gs"
	greet "go-spring.org/starter-dubbo/example-rest/idl"
)

// ── REST protocol wiring ─────────────────────────────────────────────────────
//
// The REST protocol needs an HTTP routing table on both the provider and
// consumer side. This init installs the RestServiceConfigMap — a process-wide
// singleton that must be populated before the server/client starts. It is the
// one piece of REST that cannot be hidden behind a typed stub constructor;
// changing the path or verb on one side without updating the other silently
// produces 404s or 405s.

func init() {
	config.SetRestConsumerServiceConfigMap(map[string]*config.RestServiceConfig{
		greet.GreetServiceInterface: {
			// resty is the only client implementation shipped with dubbo-go v3.
			Client:   "resty",
			Produces: "application/json",
			Consumes: "application/json",
			RestMethodConfigsMap: map[string]*config.RestMethodConfig{
				greet.MethodGreet: {
					InterfaceName:  greet.GreetServiceInterface,
					MethodName:     greet.MethodGreet,
					Path:           greet.GreetPath,
					MethodType:     greet.GreetHTTPMethod,
					Produces:       "application/json",
					Consumes:       "application/json",
					QueryParamsMap: map[int]string{0: greet.GreetQueryName},
					Body:           -1,
				},
			},
		},
	})
}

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
		dubbo.WithName("rest-demo"),
		dubbo.WithRegistry(registry.WithEtcdV3(), registry.WithAddress("127.0.0.1:2379")),
		dubbo.WithMetrics(metrics.WithEnabled(), metrics.WithPrometheus(), metrics.WithPrometheusExporterEnabled(),
			metrics.WithPort(9091), metrics.WithPath("/metrics")),
		dubbo.WithTracing(trace.WithEnabled(), trace.WithOtlpGrpcExporter(), trace.WithEndpoint("127.0.0.1:4317"),
			trace.WithInsecure(), trace.WithW3cPropagator(), trace.WithAlwaysMode(), trace.WithRatio(1.0)),
	)
	if err != nil {
		return nil, err
	}
	// The REST protocol is served on the Triple transport, so the consumer
	// dials the discovered endpoint with the Triple protocol.
	cli, err := ins.NewClient(client.SetClientConsumer(&global.ConsumerConfig{Protocol: "rest"}))
	if err != nil {
		return nil, err
	}
	// Reference tuning: 3s per call.
	svc, err := NewGreetService(cli, client.WithRequestTimeout(3*time.Second))
	if err != nil {
		return nil, err
	}
	return &Consumer{Svc: svc}, nil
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

// runTest exercises the Greet RPC end-to-end via the typed stub
// and asserts on the echoed value.
func runTest(c *Consumer) {
	ctx := context.Background()

	want := "Hello, Dubbo-Go!"
	resp, err := c.Svc.Greet(ctx, want)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error calling %s: %v\n", greet.MethodGreet, err)
		os.Exit(1)
	}

	fmt.Println("Response from discovered provider:", resp)
	if resp != want {
		fmt.Fprintf(os.Stderr, "unexpected greet body: %q\n", resp)
		os.Exit(1)
	}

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
