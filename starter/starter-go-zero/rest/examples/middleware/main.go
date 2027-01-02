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

// Command examples/middleware shows the middleware split:
//
//   - go-zero's built-in middlewares (recovery, log, timeout, stats and the
//     rest) are switched by the native RestConf in conf/api.yaml, so they are
//     configuration, not code.
//   - the application's own middleware is installed on the live server with
//     s.Use inside the Server bean.
//
// A panic in the handler is recovered by go-zero's built-in recovery; the
// process stays up and the next call succeeds. The app self-asserts this and
// exits non-zero on failure.
package main

import (
	"context"
	"fmt"
	"net/http"
	"sync/atomic"

	"github.com/zeromicro/go-zero/rest"
	"github.com/zeromicro/go-zero/rest/httpx"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/cloud/smoke"
	"go-spring.org/spring/gs"
	StarterGoZeroREST "go-spring.org/starter-go-zero/rest"
)

func init() {
	gs.Provide(func() *apiServer { return &apiServer{} }).Name("go-zero-rest").As[StarterGoZeroREST.Server]()
}

// apiServer mounts this example's routes and middleware on a server built by
// NewInstance. It counts invocations of the application's middleware, so the
// self-test can prove the middleware is really in the chain, not just present
// in the route table.
type apiServer struct {
	calls atomic.Int64
}

func (s *apiServer) Build(_ context.Context, _ string, config StarterGoZeroREST.Config, _ *inbound.Runtime) (*StarterGoZeroREST.Instance, error) {
	instance, err := StarterGoZeroREST.NewInstance(config, nil)
	if err != nil {
		return nil, err
	}
	// Use appends to go-zero's own chain. The built-in recovery wraps
	// the application's middleware, so a panic below is recovered
	// natively.
	instance.REST.Use(s.counting)
	instance.REST.Use(requestID)
	instance.REST.AddRoute(rest.Route{Method: http.MethodGet, Path: "/greet", Handler: greet})
	instance.REST.AddRoute(rest.Route{Method: http.MethodGet, Path: "/panic", Handler: boom})
	return instance, nil
}

// counting is the application's middleware: it counts and passes through.
func (s *apiServer) counting(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s.calls.Add(1)
		next(w, r)
	}
}

// requestID stamps a request id on the response, from the request when the
// caller supplied one.
func requestID(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get("x-request-id")
		if id == "" {
			id = "generated"
		}
		w.Header().Set("x-request-id", id)
		next(w, r)
	}
}

func greet(w http.ResponseWriter, r *http.Request) {
	httpx.OkJson(w, map[string]string{"message": "Hi, " + r.URL.Query().Get("name")})
}

// boom panics on purpose. go-zero's built-in RecoverHandler turns it into a 500
// instead of killing the process.
func boom(http.ResponseWriter, *http.Request) {
	panic("boom")
}

func main() {
	smoke.Run(runTest)
}

// The parameter is what the self-test is given: the address the
// spring.go-zero-rest entry listens on.
func runTest(ctx context.Context, ts *struct {
	Addr string     `value:"${spring.go-zero-rest.addr}"`
	API  *apiServer `autowire:"go-zero-rest"`
}) {
	base := "http://" + ts.Addr

	// The application's middleware ran and its header reached the client.
	resp := do(ctx, base, http.MethodGet, "/greet?name=world").
		AssertStatus(http.StatusOK).
		AssertHeader("x-request-id", "generated")
	fmt.Println("application middleware ran:", resp.Body)

	// A panic in the handler is recovered by go-zero's built-in recovery.
	do(ctx, base, http.MethodGet, "/panic").AssertStatus(http.StatusInternalServerError)
	fmt.Println("panic recovered by the native recovery middleware")

	// The process is still serving: recovery did not take the server down.
	do(ctx, base, http.MethodGet, "/greet?name=after").AssertStatus(http.StatusOK)
	if got := ts.API.calls.Load(); got < 3 {
		smoke.Fail("application middleware calls = %d, want at least 3", got)
	}
	fmt.Println("server still serving after the panic; middleware calls:", ts.API.calls.Load())
}

// do sends a body-less request to the route at path.
func do(ctx context.Context, base, method, path string) smoke.Resp {
	req, _ := http.NewRequestWithContext(ctx, method, base+path, nil)
	return smoke.Do(req)
}
