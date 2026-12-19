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
	"os"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"time"

	"dubbo.apache.org/dubbo-go/v3/client"
	"dubbo.apache.org/dubbo-go/v3/protocol/triple/triple_protocol"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/smoke"
	StarterDubbo "go-spring.org/starter-dubbo"
	greet "go-spring.org/starter-dubbo/examples/retry/idl/proto"
)

// service is registered on the server and read by the self-test in the same
// process: its attempt counter is the evidence that the client really
// re-issued requests.
var service = &GreetProvider{}

// addr is the configured server entry's address; the smoke client dials it
// directly, so no registry is needed.
const addr = "127.0.0.1:20003"

// smokeClient is the starter's *client.Client, captured when the container
// wires the bean below. smoke.Main starts the check before wiring completes, so
// dialClient waits for it. Exporting the bean as a Rooter is what makes an
// otherwise uninjected bean get built at all.
var smokeClient *client.Client

type clientRef struct{}

func dialClient() *client.Client {
	start := time.Now()
	for smokeClient == nil {
		if time.Since(start) > 30*time.Second {
			smoke.Fail("starter client bean was never constructed")
		}
		time.Sleep(10 * time.Millisecond)
	}
	return smokeClient
}

func init() {
	// The starter registers no service: the Server bean named after the entry
	// registers the example's.
	gs.Provide(func(asm *StarterDubbo.Assembly) StarterDubbo.Server { return &apiServer{asm: asm} }).Name("retry")

	gs.Provide(func(cli *client.Client) *clientRef {
		smokeClient = cli
		return &clientRef{}
	}).As[gs.Rooter]()
}

// apiServer registers this example's services on a server built by
// Assembly.NewServer.
type apiServer struct {
	asm *StarterDubbo.Assembly
}

func (s *apiServer) Build(ctx context.Context, name string, config StarterDubbo.ServerConfig, _ *inbound.Runtime) (*StarterDubbo.Instance, error) {
	instance, err := s.asm.NewServer(name, config)
	if err != nil {
		return nil, err
	}
	n := instance.Native
	if err := greet.RegisterGreetServiceHandler(n, service); err != nil {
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
	smoke.Main(func() {
		runTest()
	}, "Follow the README commands in another terminal.")
}

func runTest() {
	ctx := context.Background()

	// The server serves once the container is ready; retry until it answers,
	// bounded to 5s. "ready" is not "flaky", so this does not touch the
	// counter.
	readySvc, err := greet.NewGreetService(dialClient(), client.WithURL(addr))
	if err != nil {
		smoke.Fail("create readiness greet service: %v", err)
	}
	for start := time.Now(); ; {
		if _, err := readySvc.Greet(ctx, &greet.GreetRequest{Name: "ready"}); err == nil {
			break
		} else if time.Since(start) > 5*time.Second {
			smoke.Fail("call before the retry case: %v", err)
		}
		time.Sleep(100 * time.Millisecond)
	}

	// retries=2: three attempts. The first two answer CodeUnavailable, which
	// failover retries, so the application only sees the third result.
	service.attempts.Store(0)
	retrying := dial(2)
	rsp, err := retrying.Greet(ctx, &greet.GreetRequest{Name: "flaky"})
	if err != nil {
		smoke.Fail("retry: got %v, want a successful third attempt", err)
	}
	if attempts := service.attempts.Load(); attempts != 3 {
		smoke.Fail("retry: server saw %d attempts, want 3", attempts)
	}
	if want := "Hello, flaky!"; rsp.Greeting != want {
		smoke.Fail("retry: got %q want %q", rsp.Greeting, want)
	}
	fmt.Printf("retry: server saw %d attempts, third returned: %s\n",
		service.attempts.Load(), rsp.Greeting)

	// retries=0: one attempt. The same handler still fails its first attempt,
	// and with no re-issue the error reaches the caller.
	service.attempts.Store(0)
	once := dial(0)
	_, err = once.Greet(ctx, &greet.GreetRequest{Name: "flaky"})
	if err == nil {
		smoke.Fail("retries=0: got nil error, want the first attempt's failure")
	}
	if code := triple_protocol.CodeOf(err); code != triple_protocol.CodeUnavailable {
		smoke.Fail("retries=0: got code %d, want %d (Unavailable): %v", code, triple_protocol.CodeUnavailable, err)
	}
	if attempts := service.attempts.Load(); attempts != 1 {
		smoke.Fail("retries=0: server saw %d attempts, want 1", attempts)
	}
	fmt.Printf("retries=0: server saw %d attempt, error: %v\n", service.attempts.Load(), err)

	// The marker check.sh greps: a green exit alone would also cover a process
	// that shut down before the assertions ran.
	fmt.Println("SMOKE OK")
}

// dial creates a direct client for addr with the given retry budget and
// returns the greet service on it.
func dial(retries int) greet.GreetService {
	svc, err := greet.NewGreetService(dialClient(),
		client.WithURL(addr),
		client.WithRetries(retries),
	)
	if err != nil {
		smoke.Fail("create greet service with retries=%d: %v", retries, err)
	}
	return svc
}

// init sets the working directory of the application to the directory where
// this source file resides, so relative config loading works from any cwd.
func init() {
	var execDir string
	_, filename, _, ok := runtime.Caller(0)
	if ok {
		execDir = filepath.Dir(filename)
	}
	if err := os.Chdir(execDir); err != nil {
		panic(err)
	}
	workDir, err := os.Getwd()
	if err != nil {
		panic(err)
	}
	fmt.Println(workDir)
}
