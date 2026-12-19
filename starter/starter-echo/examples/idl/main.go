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

// Command example is starter-echo's idl example: the routes, their parameter
// binding and their validation all come from idl/greet.idl, compiled by
// gs-http-gen into framework-agnostic routers. The application implements the
// generated GreetService and mounts the routers with starter-echo's idl
// package; no handler parses a parameter or checks a rule by hand. It calls
// its own routes once up and exits non-zero on a wrong answer.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/labstack/echo/v4"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/smoke"
	StarterEcho "go-spring.org/starter-echo"
	"go-spring.org/starter-echo/examples/idl/idl/greet"
	"go-spring.org/starter-echo/router"
	"go-spring.org/stdlib/httpsvr"
)

func init() {
	gs.Provide(func() StarterEcho.Server { return apiServer{} }).Name("api")

	// httpsvr reports a request that failed to bind or validate through
	// ErrorHandler, whose default answers 500 in plain text. A request the IDL
	// rejects is the caller's mistake, so this example answers 400 JSON. It
	// cannot tell a rejected request from a response that failed to encode —
	// httpsvr passes no typed error — and here every response is a plain
	// struct, so nothing else reaches the handler.
	httpsvr.ErrorHandler = func(_ *http.Request, w http.ResponseWriter, err error) {
		w.Header().Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
	}
}

// apiServer mounts this example's routes on a server built by NewInstance.
type apiServer struct{}

func (apiServer) Build(ctx context.Context, name string, config StarterEcho.Config,
	runtime *inbound.Runtime) (*StarterEcho.Instance, error) {
	s, err := StarterEcho.NewInstance(config)
	if err != nil {
		return nil, err
	}
	// Routers is the generator's output: one entry per IDL rpc, bound to
	// the service above. Mounting it is the only line that knows about echo.
	routers := greet.Routers(&greetService{}, router.NewRequestContext)
	if err := router.Mount(s.Echo, routers); err != nil {
		return nil, err
	}
	return s, nil
}

// greetService implements the interface gs-http-gen generated from
// idl/greet.idl. It is plain Go: no echo, no HTTP.
type greetService struct{}

// Greet answers "Hello, <name>!"; with verbose the name is repeated once.
func (greetService) Greet(_ context.Context, req *greet.GreetReq) *greet.GreetResp {
	greeting := "Hello, " + req.Name + "!"
	if req.Verbose != nil && *req.Verbose {
		greeting = "Hello, " + req.Name + ", " + req.Name + "!"
	}
	return &greet.GreetResp{Greeting: &greeting}
}

// CreateOrder echoes the validated order with a deterministic id.
func (greetService) CreateOrder(_ context.Context, req *greet.CreateOrderReq) *greet.OrderResp {
	orderID := "ord-" + req.Item
	return &greet.OrderResp{OrderId: &orderID, Item: &req.Item, Count: &req.Count}
}

func (greetService) Ticks(_ context.Context, req *greet.TicksReq, out chan<- *httpsvr.Event[*greet.TickEvent]) {
	count := int64(3)
	if req.Count != nil {
		count = *req.Count
	}
	for i := int64(0); i < count; i++ {
		seq, tick := i, "tick-"+strconv.FormatInt(i, 10)
		out <- (&httpsvr.Event[*greet.TickEvent]{}).Data(&greet.TickEvent{Seq: &seq, Tick: &tick})
	}
}

func main() {
	smoke.Main(func() {
		smoke.WaitReady(appBase, 5*time.Second)
		runTest()
	}, "curl -i http://127.0.0.1:8044/greet/Ada")
}

const appBase = "http://127.0.0.1:8044"

// runTest asserts the three IDL endpoints and the validation the IDL
// declares; a wrong answer exits non-zero.
func runTest() {
	// Path parameter bound from the route the IDL declares.
	smoke.Get(appBase + "/greet/Ada").
		AssertStatus(http.StatusOK).
		AssertBody(`{"greeting":"Hello, Ada!"}`)

	// Query parameter bound by the IDL.
	smoke.Get(appBase + "/greet/Ada?verbose=true").
		AssertStatus(http.StatusOK).
		AssertBody(`{"greeting":"Hello, Ada, Ada!"}`)

	// JSON body decoded and validated by the generated code, then answered.
	order := func(body string) smoke.Resp {
		return smoke.Post(appBase+"/orders", echo.MIMEApplicationJSON, body)
	}
	order(`{"item":"book","count":2}`).
		AssertStatus(http.StatusOK).
		AssertBody(`{"order_id":"ord-book","item":"book","count":2}`)

	// count=101 breaks the IDL's validate rule, so the request is rejected
	// before the handler runs: no handler code validated anything. The
	// generated message names the Go field (CreateOrderReq.Count), not the
	// wire name.
	tooMany := order(`{"item":"book","count":101}`).
		AssertStatus(http.StatusBadRequest).Body
	if !strings.Contains(strings.ToLower(tooMany), "count") {
		smoke.Fail("count=101: body %s does not name the field", tooMany)
	}

	// A missing required field is rejected the same way.
	noCount := order(`{"item":"book"}`).
		AssertStatus(http.StatusBadRequest).Body
	if !strings.Contains(strings.ToLower(noCount), "count") {
		smoke.Fail("missing count: body %s does not name the field", noCount)
	}

	// A path parameter the IDL bounds is validated too.
	longName := smoke.Get(appBase + "/greet/" + strings.Repeat("x", 33)).
		AssertStatus(http.StatusBadRequest).Body
	if !strings.Contains(strings.ToLower(longName), "name") {
		smoke.Fail("long name: body %s does not name the field", longName)
	}

	// The SSE endpoint declared in the IDL streams its events.
	resp, events, _ := smoke.Stream(appBase + "/ticks?count=3")
	if ct := resp.Header.Get(echo.HeaderContentType); !strings.HasPrefix(ct, "text/event-stream") {
		smoke.Fail("ticks: Content-Type is %q, want text/event-stream", ct)
	}
	if len(events) != 3 {
		smoke.Fail("ticks: got %d events, want 3", len(events))
	}
	for i, ev := range events {
		if want := fmt.Sprintf(`{"seq":%d,"tick":"tick-%d"}`, i, i); ev != want {
			smoke.Fail("ticks: event %d is %s, want %s", i, ev, want)
		}
	}

	// An explicit count is honoured.
	_, events, _ = smoke.Stream(appBase + "/ticks?count=5")
	if len(events) != 5 {
		smoke.Fail("ticks: got %d events, want 5", len(events))
	}

	// The marker check.sh greps: a green exit alone would also cover a process
	// that shut down before the assertions ran.
	fmt.Println("SMOKE OK")
}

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
