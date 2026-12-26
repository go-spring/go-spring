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

// Command example-retry shows tRPC-Go's retry and hedging strategies, both
// provided by the slime plugin and configured in trpc_go.yaml. Greet is
// retried on a configured error code; Hedge starts a second attempt when the
// first is slow. The policies are selected by callee method, so the two RPCs
// in greet.proto get one each.
//
// The app self-asserts against the running server and exits non-zero on
// failure.
package main

import (
	"context"
	"fmt"
	"sync/atomic"
	"time"

	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/cloud/smoke"
	"go-spring.org/spring/gs"
	StarterTRPC "go-spring.org/starter-trpc"
	greet "go-spring.org/starter-trpc/examples/retry/idl"
	_ "trpc.group/trpc-go/trpc-filter/slime"
	"trpc.group/trpc-go/trpc-go/errs"
)

func init() {
	// The GreetServiceImpl is a bean, injected into the Server constructor,
	// so the self-test can read its attempt counters.
	gs.Provide(func(svc *GreetServiceImpl) StarterTRPC.Server { return &apiServer{svc: svc} }).Name("trpc")
	gs.Provide(func() *GreetServiceImpl { return &GreetServiceImpl{} }).Name("greetService")
}

// apiServer registers this example's services on a server built by NewInstance.
type apiServer struct {
	svc *GreetServiceImpl
}

func (a *apiServer) Build(ctx context.Context, name string, config StarterTRPC.Config, runtime *inbound.Runtime) (*StarterTRPC.Instance, error) {
	s, err := StarterTRPC.NewInstance()
	if err != nil {
		return nil, err
	}
	greet.RegisterGreetServiceService(s, a.svc)
	return s, nil
}

// GreetServiceImpl implements the GreetService defined in greet.proto.
type GreetServiceImpl struct {
	flaky atomic.Int64 // attempts of Greet("flaky")
	hedge atomic.Int64 // attempts of Hedge
}

// Greet fails the first two "flaky" attempts with a framework error code the
// retry policy names, so the third attempt is the one that succeeds.
func (s *GreetServiceImpl) Greet(ctx context.Context, req *greet.GreetRequest) (*greet.GreetResponse, error) {
	if req.Name == "flaky" && s.flaky.Add(1) <= 2 {
		return nil, errs.NewFrameError(errs.RetServerSystemErr, "flaky failure")
	}
	return &greet.GreetResponse{Greeting: "Hello, " + req.Name + "!"}, nil
}

// Hedge answers slowly. The hedging policy starts another attempt after
// `hedging_delay`, so more than one attempt reaches this handler before the
// first response is returned.
func (s *GreetServiceImpl) Hedge(ctx context.Context, req *greet.GreetRequest) (*greet.GreetResponse, error) {
	s.hedge.Add(1)
	time.Sleep(150 * time.Millisecond)
	return &greet.GreetResponse{Greeting: "Hedged hello, " + req.Name + "!"}, nil
}

func main() {
	smoke.Run(runTest, "Follow the README commands in another terminal.")
}

// runTest self-asserts the retried call and the hedged call. It is given the
// Greet service bean, whose attempt counters are the evidence that the client
// really re-issued requests.
func runTest(ctx context.Context, ts *struct {
	Service *GreetServiceImpl `autowire:"greetService"`
}) {

	proxy := greet.NewGreetServiceClientProxy()

	// The server serves once the container is ready.
	smoke.Retry(func() error {
		_, err := proxy.Greet(ctx, &greet.GreetRequest{Name: "ready"})
		return err
	}, 5*time.Second, "call before the retry case")

	// Retry: the first two attempts answer code 31, which retry1 names as
	// retryable; the third succeeds. The application sees only the success.
	ts.Service.flaky.Store(0)
	rsp, err := proxy.Greet(ctx, &greet.GreetRequest{Name: "flaky"})
	if err != nil {
		smoke.Fail("retry: got %v, want a successful third attempt", err)
	}
	if attempts := ts.Service.flaky.Load(); attempts != 3 {
		smoke.Fail("retry: server saw %d attempts, want 3", attempts)
	}
	fmt.Println("retry: third attempt returned:", rsp.Greeting)

	// Hedging: the handler takes 150ms, the policy starts a new attempt every
	// 30ms, so several attempts are in flight before the first answer arrives.
	ts.Service.hedge.Store(0)
	start := time.Now()
	rsp, err = proxy.Hedge(ctx, &greet.GreetRequest{Name: "Go-Spring"})
	if err != nil {
		smoke.Fail("hedging: %v", err)
	}
	// Let the remaining attempts reach the server before reading the count.
	time.Sleep(100 * time.Millisecond)
	attempts := ts.Service.hedge.Load()
	if attempts < 2 {
		smoke.Fail("hedging: server saw %d attempt(s), want at least 2", attempts)
	}
	if elapsed := time.Since(start); elapsed >= time.Second {
		smoke.Fail("hedging: the call took %s, want the first attempt's latency", elapsed)
	}
	fmt.Printf("hedging: %d attempts for one call, answered in %s: %s\n",
		attempts, time.Since(start).Round(time.Millisecond), rsp.Greeting)
}
