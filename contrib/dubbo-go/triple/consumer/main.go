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

	_ "dubbo.apache.org/dubbo-go/v3/imports"
	greet "go-spring.org/dubbo-go/triple/idl"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	StarterDubbo "go-spring.org/starter-dubbo"
)

// Consumer calls the GreetService discovered through the registry. Rather than
// holding the raw *client.Client and rebuilding the stub on every call, it
// depends on the greet.GreetService stub bean (registered in main below, which
// itself is built from starter-dubbo's single global client) - the same layering
// real apps use: a business bean depends on the typed RPC stub, the stub depends
// on the client, the same way the redis example autowires *redis.Client into its
// Service bean.
type Consumer struct {
	Svc greet.GreetService `autowire:""`
}

// Greet invokes the Greet RPC through the autowired typed stub. Unlike the
// classic Dubbo/Hessian2 sibling, Triple has a code-generated stub, so the stub
// bean calls svc.Greet directly - no reflective conn.CallUnary and no per-call
// dial (the stub is built once, when the bean is wired).
func (c *Consumer) Greet(ctx context.Context, name string) (string, error) {
	resp, err := c.Svc.Greet(ctx, &greet.GreetRequest{Name: name})
	if err != nil {
		return "", err
	}
	return resp.Greeting, nil
}

func main() {
	// Register the Triple-generated GreetService stub as a bean (instead of
	// rebuilding it on every call). StarterDubbo.RegisterReference wires the
	// single global client (autowired by type) and the per-reference config
	// under ${spring.dubbo.client.references.greet} into the stub constructor -
	// a starter helper reusable for any stub. The stub bean is then autowired
	// into Consumer below (business bean -> RPC stub -> client).
	StarterDubbo.RegisterReference("greet", greet.NewGreetService)

	// Consumer is not referenced by any other bean, so register it as a root
	// object and grab the handle to drive the one-shot call from runTest.
	svrBean := gs.Provide(&Consumer{}).Export(gs.As[gs.Rooter]())

	go func() {
		time.Sleep(time.Millisecond * 500)
		runTest(svrBean.Interface().(*Consumer))
	}()

	// The consumer runs server-less: no HTTP server (disabled in
	// consumer/conf/app.properties) and no Dubbo server (no ServiceRegister
	// bean, so starter-dubbo's server condition never fires), so gs.Run() simply
	// blocks until runTest sends SIGTERM.
	gs.Run()
}

// greetCalls is how many RPCs runTest issues. A single call is enough to prove
// wiring, but it leaves the observability backends nearly empty (one span, one
// log line, a counter of 1). Issuing a batch gives Prometheus a counter worth
// graphing, Jaeger a handful of traces to browse, and Loki several structured
// log lines to query - so the manual verification steps in the README show real
// data, not a lone sample.
const greetCalls = 20

// runTest exercises the Greet RPC end-to-end and asserts on the echoed value.
// It first makes the canonical call (whose printed line scripts/smoke-test.sh
// greps for), then a batch of further calls to populate the observability
// stack. On any failure it exits(1); on success it sends SIGTERM so gs.Run()
// shuts down cleanly, making the process exit code the smoke-test result for
// scripts/smoke-test.sh.
func runTest(c *Consumer) {
	ctx := context.Background()

	// Canonical call: deterministic payload the provider echoes back.
	// scripts/smoke-test.sh asserts on the printed line below, so keep its
	// wording stable.
	want := "Hello, Dubbo-Go!"
	resp, err := c.Greet(ctx, want)
	if err != nil {
		log.Error(ctx, log.TagAppDef, err, "error calling Greet")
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
