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

// Package main is starter-grpc-client's governance example: outbound timeout,
// retry, circuit-breaker and rate-limit rules are read from conf/*.properties
// through FileSources and update the running gRPC client without a restart.
// The rules target the connection's service label, grpc:echo.
package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"sync/atomic"
	"time"

	"go-spring.org/cloud/discovery"
	"go-spring.org/cloud/governance/dataplane/outbound"
	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
	"go-spring.org/cloud/smoke"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	StarterGRPCClient "go-spring.org/starter-grpc-client"
	"go-spring.org/starter-grpc-client/examples/basic/idl/proto"
	"go.opentelemetry.io/otel/attribute"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
)

// serviceName is the discovery service the connection dials; its governance
// label is StarterGRPCClient.GovernLabel(serviceName) == "grpc:echo".
const serviceName = "echo"

const slowDelay = 500 * time.Millisecond

// Service consumes the starter dialer and the container runtime: the runtime
// supplies the resilience executor the smoke's unary guard runs RPCs under.
type Service struct {
	Client  *StarterGRPCClient.Client `autowire:"grpc-client"`
	Runtime *outbound.Runtime         `autowire:""`
	Backend *echoBackend              `autowire:""`
}

// echoBackend is the in-process backend. The smoke flips its modes while the
// client runs: "slow" delays a response past a tight timeout, "fail-once"
// fails exactly one attempt to exercise retry.
type echoBackend struct {
	proto.UnimplementedEchoServiceServer
	failRemaining atomic.Int32
}

func (b *echoBackend) Echo(ctx context.Context, req *proto.EchoRequest) (*proto.EchoResponse, error) {
	switch req.Message {
	case "slow":
		select {
		case <-time.After(slowDelay):
		case <-ctx.Done():
			return nil, status.FromContextError(ctx.Err()).Err()
		}
	case "fail-once":
		if n := b.failRemaining.Load(); n > 0 && b.failRemaining.CompareAndSwap(n, n-1) {
			return nil, status.Error(codes.Unavailable, "backend failing once")
		}
	}
	return &proto.EchoResponse{Message: "echo: " + req.Message}, nil
}

// guardUnary installs the outbound governance executor on the gRPC connection:
// each RPC runs through chain.Run under the connection's service label, so
// timeout/retry, breaker and rate-limit rules apply and hot-reload like every
// other governed client starter.
func guardUnary(exec chain.Executor, service string) grpc.UnaryClientInterceptor {
	return func(ctx context.Context, method string, req, reply any, cc *grpc.ClientConn, invoker grpc.UnaryInvoker, opts ...grpc.CallOption) error {
		op := chain.Operation{
			Service: service,
			Request: chain.Request{System: "grpc", Action: method},
			Observe: chain.Observe{
				Metric: chain.Metric{Name: "rpc.client", Attrs: []attribute.KeyValue{
					attribute.String("rpc.system", "grpc"),
					attribute.String("rpc.method", method),
				}},
				Span: chain.Span{Attrs: []attribute.KeyValue{
					attribute.String("rpc.system", "grpc"),
					attribute.String("rpc.method", method),
				}},
				Log: chain.Log{
					QuietSuccess: true,
					Fields:       []log.Field{log.String("rpc.method", method)},
				},
			},
		}
		_, err := chain.Run(ctx, exec, op, func(ctx context.Context, _ chain.Peer) (struct{}, error) {
			return struct{}{}, invoker(ctx, method, req, reply, cc, opts...)
		}, chain.RetryOn(func(err error) bool {
			return status.Code(err) == codes.Unavailable
		}))
		return err
	}
}

func main() {
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		smoke.Fail("listen: %v", err)
	}
	backend := &echoBackend{}
	srv := grpc.NewServer()
	proto.RegisterEchoServiceServer(srv, backend)
	go func() { _ = srv.Serve(lis) }()

	gs.Provide(func() *echoBackend { return backend })
	gs.Provide(func() (discovery.Discovery, error) {
		return discovery.NewStaticDiscovery(discovery.Endpoint{Addr: lis.Addr().String(), Healthy: true}), nil
	}).Name("default")
	gs.Provide(&Service{}).As[gs.Rooter]()

	smoke.Run(runTest, "the governance smoke runs once on startup and exits.")
}

func runTest(ctx context.Context, ts *struct {
	Service *Service `autowire:""`
}) {
	service := StarterGRPCClient.GovernLabel(serviceName)
	exec := ts.Service.Runtime.ExecutorFor("grpc", service, nil, resilience.TimeoutRetry{})
	conn, err := ts.Service.Client.Dial(serviceName, "",
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithChainUnaryInterceptor(guardUnary(exec, service)))
	if err != nil {
		smoke.Fail("dial: %v", err)
	}
	defer conn.Close()
	client := proto.NewEchoServiceClient(conn)

	call := func(msg string) error {
		callCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		_, err := client.Echo(callCtx, &proto.EchoRequest{Message: msg}, grpc.WaitForReady(true))
		return err
	}
	failOnce := func() error {
		ts.Service.Backend.failRemaining.Store(1)
		return call("fail-once")
	}

	original := snapshotRules()
	fail := func(format string, args ...any) {
		restoreRules(original)
		smoke.Fail(format, args...)
	}

	if err := call("hello"); err != nil {
		fail("baseline echo: %v", err)
	}

	// Hot reload timeout: a tiny timeout makes the slow RPC fail with
	// ErrCallTimeout; restoring the budget lets the same slow call through.
	if err := applyRules(map[string]string{"conf/timeoutretry.properties": tinyTimeoutRule}, func() error {
		if err := call("slow"); !isTimeout(err) {
			return fmt.Errorf("want timeout, got %v", err)
		}
		return nil
	}); err != nil {
		fail("timeout rule hot reload: %v", err)
	}
	if err := applyRules(map[string]string{"conf/timeoutretry.properties": generousTimeoutRule}, func() error {
		return call("slow")
	}); err != nil {
		fail("timeout rule restore: %v", err)
	}

	// Hot reload retry: with retries off a one-shot Unavailable fails the RPC;
	// with one retry the same failure recovers on the second attempt.
	if err := applyRules(map[string]string{"conf/timeoutretry.properties": noRetryRule}, func() error {
		if err := failOnce(); err == nil {
			return fmt.Errorf("call unexpectedly succeeded with retries disabled")
		}
		return nil
	}); err != nil {
		fail("retry-off rule hot reload: %v", err)
	}
	if err := applyRules(map[string]string{"conf/timeoutretry.properties": retryOnceRule}, func() error {
		if err := failOnce(); err != nil {
			return fmt.Errorf("retry did not recover: %v", err)
		}
		return nil
	}); err != nil {
		fail("retry rule hot reload: %v", err)
	}

	// Hot reload breaker: threshold 1 trips on one timeout failure, so the next
	// RPC fast-fails with ErrCircuitOpen without reaching the backend.
	if err := applyRules(map[string]string{"conf/timeoutretry.properties": tinyTimeoutRule}, func() error {
		if err := call("slow"); !isTimeout(err) {
			return fmt.Errorf("want timeout, got %v", err)
		}
		return nil
	}); err != nil {
		fail("timeout rule hot reload before breaker: %v", err)
	}
	if err := applyRules(map[string]string{"conf/breaker.properties": tripBreakerRule}, func() error {
		if err := call("slow"); errors.Is(err, chain.ErrCircuitOpen) {
			return nil
		}
		if err := call("slow"); errors.Is(err, chain.ErrCircuitOpen) {
			return nil
		}
		return fmt.Errorf("breaker did not open on timeout failure")
	}); err != nil {
		fail("breaker hot rule opens the circuit: %v", err)
	}
	// A changed breaker document resets the breaker table; restoring the timeout
	// budget lets calls through again.
	if err := applyRules(map[string]string{
		"conf/breaker.properties":      noTripBreakerRule,
		"conf/timeoutretry.properties": generousTimeoutRule,
	}, func() error {
		return call("hello")
	}); err != nil {
		fail("breaker reset: %v", err)
	}

	// Rate limit: a rule pushed while running turns part of a burst away with
	// ErrRateLimited.
	if err := applyRules(map[string]string{"conf/ratelimit.properties": tightRateLimitRule}, func() error {
		time.Sleep(1100 * time.Millisecond)
		var rejected int
		for range 15 {
			err := call("hello")
			if errors.Is(err, chain.ErrRateLimited) {
				rejected++
			} else if err != nil {
				return fmt.Errorf("unexpected error: %v", err)
			}
		}
		if rejected == 0 {
			return fmt.Errorf("rate limit did not reject any call")
		}
		return nil
	}); err != nil {
		fail("rate limit hot reload: %v", err)
	}

	restoreRules(original)
	fmt.Println("governance OK: timeout/retry, breaker and rate-limit rules hot reloaded")
}

// isTimeout recognizes the chain timeout both as its own sentinel and as the
// gRPC deadline status the invoker returns when the attempt context expires.
func isTimeout(err error) bool {
	return errors.Is(err, chain.ErrCallTimeout) ||
		errors.Is(err, context.DeadlineExceeded) ||
		status.Code(err) == codes.DeadlineExceeded
}

// applyRules rewrites the rule files until cond observes the new rules holding.
// The rewrite repeats so a filesystem event that raced the watcher's start is
// not lost.
func applyRules(files map[string]string, cond func() error) error {
	deadline := time.Now().Add(10 * time.Second)
	var last error
	for time.Now().Before(deadline) {
		for path, body := range files {
			if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
				return err
			}
		}
		if err := cond(); err == nil {
			return nil
		} else {
			last = err
		}
		time.Sleep(150 * time.Millisecond)
	}
	return fmt.Errorf("deadline exceeded: %v", last)
}

func snapshotRules() map[string][]byte {
	paths := []string{"conf/timeoutretry.properties", "conf/breaker.properties", "conf/ratelimit.properties"}
	out := make(map[string][]byte, len(paths))
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			panic(err)
		}
		out[path] = data
	}
	return out
}

func restoreRules(files map[string][]byte) {
	for path, data := range files {
		_ = os.WriteFile(path, data, 0o600)
	}
}

const tinyTimeoutRule = `services[0].service=grpc:echo
services[0].rules[0].action.exact=-
services[0].rules[0].retry.max-retries=0
services[0].rules[0].timeout=50ms
`

const generousTimeoutRule = `services[0].service=grpc:echo
services[0].rules[0].action.exact=-
services[0].rules[0].retry.max-retries=1
services[0].rules[0].timeout=2s
`

const noRetryRule = `services[0].service=grpc:echo
services[0].rules[0].action.exact=-
services[0].rules[0].retry.max-retries=0
services[0].rules[0].timeout=2s
`

const retryOnceRule = `services[0].service=grpc:echo
services[0].rules[0].action.exact=-
services[0].rules[0].retry.max-retries=1
services[0].rules[0].timeout=2s
`

const tripBreakerRule = `services[0].service=grpc:echo
services[0].rules[0].action.exact=-
services[0].rules[0].error-threshold=1
services[0].rules[0].open-duration=30s
`

const noTripBreakerRule = `services[0].service=grpc:echo
services[0].rules[0].action.exact=-
services[0].rules[0].error-threshold=100000
services[0].rules[0].open-duration=1s
`

const tightRateLimitRule = `services[0].service=grpc:echo
services[0].rules[0].action.exact=-
services[0].rules[0].rate-limit=2
`
