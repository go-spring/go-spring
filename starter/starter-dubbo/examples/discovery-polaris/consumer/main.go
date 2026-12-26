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

	"go-spring.org/cloud/smoke"
	"go-spring.org/spring/gs"

	// The starter owns dubbo-go's plugins and provides the process-level
	// *client.Client built from conf/dubbogo.yaml; importing it is what makes
	// the consumer gs-wired instead of hand-built.
	_ "go-spring.org/starter-dubbo"
	greet "go-spring.org/starter-dubbo/examples/discovery-polaris/idl"
)

func main() {
	// The generated constructor takes *client.Client, so gs autowires the
	// starter's client; the reference is dialed once here and shared.
	gs.Provide(greet.NewGreetService)

	smoke.Run(runTest, "Follow the README commands in another terminal.")
}

// runTest exercises the Greet RPC end-to-end and asserts on the echoed value.
// scripts/smoke-test.sh greps the printed line, so keep its wording stable.
// A failed assertion ends the process with a non-zero status; returning is what
// stops the application.
func runTest(ctx context.Context, ts *struct {
	Svc greet.GreetService `autowire:""`
}) {
	want := "Hello, Dubbo-Go!"

	// The provider registers only once it serves, and the registry propagates
	// the registration and its interface mapping asynchronously; retry the
	// discovery-backed call instead of racing it.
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
}
