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

	"go-spring.org/log"
	"go-spring.org/spring/gs"
	// The starter owns dubbo-go's plugins and provides the process-level
	// *client.Client built from conf/dubbogo.yaml.
	_ "go-spring.org/starter-dubbo"
	greet "go-spring.org/starter-dubbo/examples/discovery-nacos/idl"
)

// Consumer discovers the GreetService through Nacos and calls it. It depends on
// the typed stub, not on the raw client: the starter supplied the client, the
// generated constructor dialed the reference once.
type Consumer struct {
	Svc greet.GreetService
}

// NewConsumer receives the reference bean. The stub is a singleton for the
// whole container, so every bean depending on greet.GreetService shares one
// connection. The registry is the provider's, declared in conf/dubbogo.yaml;
// the reference is resolved by interface name (greet.GreetService).
func NewConsumer(svc greet.GreetService) *Consumer {
	return &Consumer{Svc: svc}
}

// Greet invokes the Greet RPC through the typed stub. The stub was dialed once
// when the bean was constructed, not on every call.
func (c *Consumer) Greet(ctx context.Context, name string) (string, error) {
	resp, err := c.Svc.Greet(ctx, &greet.GreetRequest{Name: name})
	if err != nil {
		return "", err
	}
	return resp.Greeting, nil
}

// Run runs once after all beans are wired, which is when the client and the
// typed stub exist. The check itself still runs in the background: on success
// it stops the process with SIGTERM, and that needs the signal handler gs
// installs only after startup completes.
func (c *Consumer) Run(ctx context.Context) error {
	go func() {
		time.Sleep(time.Millisecond * 500)
		runTest(c)
	}()
	return nil
}

func main() {
	// The generated constructor takes *client.Client, so gs autowires the
	// starter's client; the reference is dialed once here and shared.
	gs.Provide(greet.NewGreetService).Caller(1)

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
	// The provider registers only once it serves, and Nacos propagates the
	// registration and its interface mapping asynchronously; retry the
	// discovery-backed call instead of racing it.
	var resp string
	var err error
	start := time.Now()
	for {
		resp, err = c.Greet(ctx, want)
		if err == nil {
			break
		}
		if time.Since(start) > 20*time.Second {
			log.Error(ctx, log.TagAppDef, err, "error calling Greet")
			os.Exit(1)
		}
		time.Sleep(200 * time.Millisecond)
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
