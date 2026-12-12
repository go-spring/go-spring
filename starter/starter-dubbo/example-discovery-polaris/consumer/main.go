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
	"dubbo.apache.org/dubbo-go/v3/registry"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	greet "go-spring.org/starter-dubbo/example-discovery-polaris/idl"
)

// Consumer discovers the GreetService through the discovery center and calls it.
// It owns its dubbo-go client: NewConsumer builds the native instance pointed
// at the registry, dials the typed stub once and every call reuses it - the
// same layering real apps use: a business bean depends on the typed RPC stub,
// the stub depends on the client.
type Consumer struct {
	Svc greet.GreetService
}

// NewConsumer builds the consumer's dubbo-go client natively: the application
// name is its identity in Polaris, the registry is the provider's, and the
// reference is resolved by interface name (greet.GreetService). Like the old
// starter default the reference checks for providers, so a registry without
// the provider fails here instead of on the first call.
func NewConsumer() (*Consumer, error) {
	ins, err := dubbo.NewInstance(
		dubbo.WithName("greet-polaris"),
		dubbo.WithRegistry(
			registry.WithPolaris(),
			registry.WithAddress("127.0.0.1:8091"),
			registry.WithRegisterInterface(),
		),
	)
	if err != nil {
		return nil, err
	}
	cli, err := ins.NewClient(client.WithClientProtocolTriple())
	if err != nil {
		return nil, err
	}
	svc, err := greet.NewGreetService(cli)
	if err != nil {
		return nil, err
	}
	return &Consumer{Svc: svc}, nil
}

// Greet invokes the Greet RPC through the typed stub. The stub is built once
// (when the bean is constructed), not on every call.
func (c *Consumer) Greet(ctx context.Context, name string) (string, error) {
	resp, err := c.Svc.Greet(ctx, &greet.GreetRequest{Name: name})
	if err != nil {
		return "", err
	}
	return resp.Greeting, nil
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

// runTest exercises the Greet RPC end-to-end and asserts on the echoed value.
// scripts/smoke-test.sh greps the printed line, so keep its wording stable.
func runTest(c *Consumer) {
	ctx := context.Background()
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
