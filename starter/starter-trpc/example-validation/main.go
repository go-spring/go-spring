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

// Command example-validation shows request validation as a tRPC-Go filter:
// the rules are annotations in greet.proto, protoc-gen-validate turns them
// into a Validate method, and the `validation` filter named in trpc_go.yaml
// calls it before the handler runs. A request that breaks a rule never
// reaches Greet.
//
// The app self-asserts against the running server and exits non-zero on
// failure.
package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/smoke"
	StarterTRPC "go-spring.org/starter-trpc"
	greet "go-spring.org/starter-trpc/example-validation/idl"
	_ "trpc.group/trpc-go/trpc-filter/validation"
	trpc "trpc.group/trpc-go/trpc-go"
	"trpc.group/trpc-go/trpc-go/errs"
)

func init() {
	gs.Provide(func() StarterTRPC.Server { return apiServer{} }).Name("trpc")
}

// apiServer registers this example's services on a server built by NewInstance.
type apiServer struct{}

func (apiServer) Build(ctx context.Context, name string, config StarterTRPC.Config, runtime *inbound.Runtime) (*StarterTRPC.Instance, error) {
	s, err := StarterTRPC.NewInstance(config)
	if err != nil {
		return nil, err
	}
	greet.RegisterGreetServiceService(s, &GreetServiceImpl{})
	return s, nil
}

// GreetServiceImpl implements the GreetService defined in greet.proto. It
// never sees an invalid request: the validation filter rejects it first.
type GreetServiceImpl struct{}

func (s *GreetServiceImpl) Greet(ctx context.Context, req *greet.GreetRequest) (*greet.GreetResponse, error) {
	return &greet.GreetResponse{
		Greeting: fmt.Sprintf("Hello, %s (%d)!", req.Name, req.Age),
	}, nil
}

func main() {
	smoke.Main(func() {
		runTest()
	}, "Follow the README commands in another terminal.")
}

func runTest() {
	ctx := trpc.BackgroundContext()
	proxy := greet.NewGreetServiceClientProxy()

	var rsp *greet.GreetResponse
	var err error
	for start := time.Now(); ; {
		rsp, err = proxy.Greet(ctx, &greet.GreetRequest{Name: "Go-Spring", Age: 10})
		if err == nil {
			break
		}
		if time.Since(start) > 5*time.Second {
			smoke.Fail("call with a valid request: %v", err)
		}
		time.Sleep(100 * time.Millisecond)
	}
	fmt.Println("valid request:", rsp.Greeting)

	// name violates min_len: 1. The validation filter answers with
	// errs.RetServerValidateFail before the handler is called.
	_, err = proxy.Greet(ctx, &greet.GreetRequest{Name: "", Age: 10})
	if errs.Code(err) != errs.RetServerValidateFail {
		smoke.Fail("empty name: got %v, want code %d from the validation filter", err, errs.RetServerValidateFail)
	}
	fmt.Println("empty name rejected:", err)

	// age violates lte: 150.
	_, err = proxy.Greet(ctx, &greet.GreetRequest{Name: "too-old", Age: 200})
	if errs.Code(err) != errs.RetServerValidateFail {
		smoke.Fail("age 200: got %v, want code %d from the validation filter", err, errs.RetServerValidateFail)
	}
	fmt.Println("age 200 rejected:", err)

	// Both boundaries are inclusive and still accepted.
	if rsp, err = proxy.Greet(ctx, &greet.GreetRequest{Name: "edge", Age: 150}); err != nil {
		smoke.Fail("call at the boundary: %v", err)
	}
	fmt.Println("boundary request accepted:", rsp.Greeting)
}

// init sets the working directory of the application to the directory where
// this source file resides, so the relative trpc_go.yaml path resolves the
// same however the binary is launched.
func init() {
	var execDir string
	_, filename, _, ok := runtime.Caller(0)
	if ok {
		execDir = filepath.Dir(filename)
	}
	if err := os.Chdir(execDir); err != nil {
		panic(err)
	}
}
