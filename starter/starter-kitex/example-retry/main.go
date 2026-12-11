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

// Command example-retry shows Kitex's client-side failure retry. The policy
// is built from the kitex core packages and passed per call with
// callopt.WithRetryPolicy, so the server and the starter are untouched.
//
// The handler fails the first two "flaky" attempts with an error; the client
// predicate retries that error kind and the third attempt succeeds. The app
// asserts the server saw exactly three attempts, then calls again without a
// policy and asserts it saw one: retry is off unless the caller opts in.
// Retry is for idempotent calls only (see README).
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

	"github.com/cloudwego/kitex/client"
	"github.com/cloudwego/kitex/client/callopt"
	"github.com/cloudwego/kitex/pkg/kerrors"
	"github.com/cloudwego/kitex/pkg/retry"
	"github.com/cloudwego/kitex/pkg/rpcinfo"
	"github.com/cloudwego/kitex/pkg/transmeta"
	"github.com/cloudwego/kitex/server"
	"github.com/cloudwego/kitex/transport"
	"go-spring.org/spring/gs"
	StarterKitex "go-spring.org/starter-kitex"
	echo "go-spring.org/starter-kitex/example-retry/kitex_gen/echo"
	"go-spring.org/starter-kitex/example-retry/kitex_gen/echo/echoservice"
)

// service is registered on the server and read by the self-test in the same
// process: the attempt counter is the evidence that the client really
// re-issued requests.
var service = &EchoServiceImpl{}

func init() {
	gs.Provide(func() StarterKitex.Driver { return retryDriver{} }).Name("kitexRetryDriver").Caller(1)
}

// EchoServiceImpl implements the thrift-generated EchoService.
type EchoServiceImpl struct {
	flaky atomic.Int64
}

// Echo fails the first two "flaky" attempts and succeeds on the third. Other
// messages succeed immediately, so the readiness probe does not move the
// counter.
func (s *EchoServiceImpl) Echo(ctx context.Context, req *echo.EchoRequest) (*echo.EchoResponse, error) {
	if req.Message == "flaky" && s.flaky.Add(1) <= 2 {
		return nil, kerrors.ErrInternalException.WithCause(errors.New("flaky failure"))
	}
	return &echo.EchoResponse{Message: "Hello, " + req.Message}, nil
}

// retryDriver is the REPLACE shape: it builds the server from the entry's
// config, adds the TTHeader handler the client side needs for the same wire
// format, then registers the service. Retry itself is entirely client-side.
type retryDriver struct{}

// CreateServer builds the "retry" instance.
func (retryDriver) CreateServer(ctx context.Context, name string, c StarterKitex.Config) (*StarterKitex.Server, error) {
	opts, err := c.ServerOptions()
	if err != nil {
		return nil, err
	}
	opts = append(opts, server.WithMetaHandler(transmeta.ServerTTHeaderHandler))
	svr := server.NewServer(opts...)
	if err := echoservice.RegisterService(svr, service); err != nil {
		return nil, err
	}
	return StarterKitex.NewServer(c, svr), nil
}

// retryPolicy builds the failure retry policy: at most two retries after the
// first call, retrying errors the server reported as remote errors.
//
// A status code set with kerrors.NewBizStatusError travels on the RPCInfo's
// BizStatusErr, not as the error the retryer sees: it becomes the call's
// result only after the retry loop, so the predicate cannot match a code here.
// Match the error kind instead; narrow the predicate to the kinds your service
// considers transient. Kitex retries timeouts by default; a non-nil
// ShouldResultRetry adds this kind on top of that default.
func retryPolicy() retry.Policy {
	rr := &retry.ShouldResultRetry{
		ErrorRetryWithCtx: func(ctx context.Context, err error, ri rpcinfo.RPCInfo) bool {
			return errors.Is(err, kerrors.ErrRemoteOrNetwork)
		},
	}
	fp := retry.NewFailurePolicy()
	fp.WithMaxRetryTimes(2)
	fp.WithFixedBackOff(5)
	fp.WithSpecifiedResultRetry(rr)
	return retry.BuildFailurePolicy(fp)
}

func main() {
	gs.RunSmoke(runTest, "The retry server listens on 127.0.0.1:8890; follow the README commands in another terminal.")
}

// runTest self-asserts the retried call and the same call without a policy.
func runTest() {
	ctx := context.Background()
	cli, err := echoservice.NewClient("echo-retry",
		client.WithHostPorts("127.0.0.1:8890"),
		// TTHeader on both sides is what carries the server's error; the client
		// transport hands it to the retry predicate.
		client.WithTransportProtocol(transport.TTHeader),
		client.WithMetaHandler(transmeta.ClientTTHeaderHandler),
	)
	if err != nil {
		fail("create client: %v", err)
	}

	// The server serves once the container is ready; "ready" never fails, so
	// the probe does not touch the attempt counter.
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := cli.Echo(ctx, &echo.EchoRequest{Message: "ready"}); err == nil {
			break
		} else if time.Now().After(deadline) {
			fail("call before the retry case: %v", err)
		}
		time.Sleep(20 * time.Millisecond)
	}

	// ---- retry enabled: three attempts, the caller sees the success ----
	service.flaky.Store(0)
	rsp, err := cli.Echo(ctx, &echo.EchoRequest{Message: "flaky"}, callopt.WithRetryPolicy(retryPolicy()))
	if err != nil {
		fail("retry: got %v after %d attempts, want a successful third attempt", err, service.flaky.Load())
	}
	if attempts := service.flaky.Load(); attempts != 3 {
		fail("retry: server saw %d attempts, want 3", attempts)
	}
	fmt.Println("retry enabled: third attempt returned:", rsp.Message)

	// ---- no policy: one attempt, the server's error reaches the caller ----
	service.flaky.Store(0)
	_, err = cli.Echo(ctx, &echo.EchoRequest{Message: "flaky"})
	if err == nil {
		fail("no-retry: call succeeded, want the server's error on the first attempt")
	}
	if attempts := service.flaky.Load(); attempts != 1 {
		fail("no-retry: server saw %d attempts, want 1", attempts)
	}
	fmt.Println("retry disabled: one attempt returned:", err)
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "FAIL: "+format+"\n", args...)
	os.Exit(1)
}

// init sets the working directory of the application to the directory where
// this source file resides, so relative paths resolve the same however the
// binary is launched.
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
