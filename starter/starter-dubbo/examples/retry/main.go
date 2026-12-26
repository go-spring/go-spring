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

// Command examples/retry shows dubbo-go's default failover cluster retrying a
// failed call. The retry budget is a reference option (client.WithRetries; the
// per-call client.WithCallRetries overrides it); retries is the number of
// re-issues, so retries=2 means three attempts.
//
// Failover retries only non-business errors: a handler that returns a plain
// Go error is mapped to the Triple business code and is returned immediately.
// This handler therefore returns triple_protocol.CodeUnavailable for its first
// two attempts.
//
// The app self-asserts against the running server and exits non-zero on
// failure.
package main

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"time"

	"dubbo.apache.org/dubbo-go/v3/client"
	"dubbo.apache.org/dubbo-go/v3/protocol/triple/triple_protocol"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/cloud/smoke"
	"go-spring.org/spring/gs"
	StarterDubbo "go-spring.org/starter-dubbo"
	greet "go-spring.org/starter-dubbo/examples/retry/idl/proto"
)

func init() {
	// The starter registers no service: the Server bean named after the entry
	// registers the example's.
	gs.Provide(func(asm *StarterDubbo.Assembly, p *GreetProvider) StarterDubbo.Server {
		return &apiServer{asm: asm, p: p}
	}).Name("retry")
	gs.Provide(func() *GreetProvider { return &GreetProvider{} }).Name("greetProvider")
}

// apiServer registers this example's services on a server built by
// Assembly.NewServer.
type apiServer struct {
	asm *StarterDubbo.Assembly
	p   *GreetProvider
}

func (s *apiServer) Build(ctx context.Context, name string, config StarterDubbo.ServerConfig, _ *inbound.Runtime) (*StarterDubbo.Instance, error) {
	instance, err := s.asm.NewServer(name, config)
	if err != nil {
		return nil, err
	}
	n := instance.Native
	if err := greet.RegisterGreetServiceHandler(n, s.p); err != nil {
		return nil, err
	}
	return instance, nil
}

// GreetProvider implements the GreetServiceHandler generated from greet.proto.
type GreetProvider struct {
	// attempts counts calls whose name is "flaky".
	attempts atomic.Int64
}

// Greet fails the first two "flaky" attempts with CodeUnavailable, which the
// failover cluster treats as retryable, so the third attempt succeeds. A
// plain Go error would become CodeBizError and stop the retry.
func (p *GreetProvider) Greet(_ context.Context, req *greet.GreetRequest) (*greet.GreetResponse, error) {
	if req.Name == "flaky" && p.attempts.Add(1) <= 2 {
		return nil, triple_protocol.NewError(triple_protocol.CodeUnavailable,
			errors.New("flaky failure"))
	}
	return &greet.GreetResponse{Greeting: "Hello, " + req.Name + "!"}, nil
}

func main() {
	smoke.Run(runTest, "Follow the README commands in another terminal.")
}

// runTest self-asserts the retried call and the same call without a retry
// budget. It is given the starter's client bean, the address of the
// spring.dubbo.server.retry entry and the Greet provider bean, whose
// attempt counter is the evidence that the client really re-issued
// requests.
func runTest(ctx context.Context, ts *struct {
	Client   *client.Client `autowire:""`
	Addr     string         `value:"${spring.dubbo.server.retry.addr}"`
	Provider *GreetProvider `autowire:"greetProvider"`
}) {

	// The server serves once the container is ready; retry until it answers,
	// bounded to 5s. "ready" is not "flaky", so this does not touch the
	// counter.
	readySvc, err := greet.NewGreetService(ts.Client, client.WithURL(ts.Addr))
	if err != nil {
		smoke.Fail("create readiness greet service: %v", err)
	}
	smoke.Retry(func() error {
		_, err := readySvc.Greet(ctx, &greet.GreetRequest{Name: "ready"})
		return err
	}, 5*time.Second, "call before the retry case")

	// retries=2: three attempts. The first two answer CodeUnavailable, which
	// failover retries, so the application only sees the third result.
	ts.Provider.attempts.Store(0)
	retrying := dial(ts.Client, ts.Addr, 2)
	rsp, err := retrying.Greet(ctx, &greet.GreetRequest{Name: "flaky"})
	if err != nil {
		smoke.Fail("retry: got %v, want a successful third attempt", err)
	}
	if attempts := ts.Provider.attempts.Load(); attempts != 3 {
		smoke.Fail("retry: server saw %d attempts, want 3", attempts)
	}
	if want := "Hello, flaky!"; rsp.Greeting != want {
		smoke.Fail("retry: got %q want %q", rsp.Greeting, want)
	}
	fmt.Printf("retry: server saw %d attempts, third returned: %s\n",
		ts.Provider.attempts.Load(), rsp.Greeting)

	// retries=0: one attempt. The same handler still fails its first attempt,
	// and with no re-issue the error reaches the caller.
	ts.Provider.attempts.Store(0)
	once := dial(ts.Client, ts.Addr, 0)
	_, err = once.Greet(ctx, &greet.GreetRequest{Name: "flaky"})
	if err == nil {
		smoke.Fail("retries=0: got nil error, want the first attempt's failure")
	}
	if code := triple_protocol.CodeOf(err); code != triple_protocol.CodeUnavailable {
		smoke.Fail("retries=0: got code %d, want %d (Unavailable): %v", code, triple_protocol.CodeUnavailable, err)
	}
	if attempts := ts.Provider.attempts.Load(); attempts != 1 {
		smoke.Fail("retries=0: server saw %d attempts, want 1", attempts)
	}
	fmt.Printf("retries=0: server saw %d attempt, error: %v\n", ts.Provider.attempts.Load(), err)
}

// dial creates a direct client for addr on cli with the given retry budget
// and returns the greet service on it.
func dial(cli *client.Client, addr string, retries int) greet.GreetService {
	svc, err := greet.NewGreetService(cli,
		client.WithURL(addr),
		client.WithRetries(retries),
	)
	if err != nil {
		smoke.Fail("create greet service with retries=%d: %v", retries, err)
	}
	return svc
}
