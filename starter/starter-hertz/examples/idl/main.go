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

// Command example serves an IDL-defined API with hertz. idl/greet.idl is the
// contract — routes, parameter binding, validation rules and the OpenAPI
// document all come from it — and idl/gen.sh turns it into framework-agnostic
// routers (greet.Routers). The application implements the generated
// GreetService and mounts the routers with starter-hertz's router package; no
// handler parses a parameter or checks a rule by hand. It calls its own routes
// once up and exits non-zero on a wrong answer.
package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/smoke"
	StarterHertz "go-spring.org/starter-hertz"
	"go-spring.org/starter-hertz/examples/idl/idl/greet"
	"go-spring.org/starter-hertz/router"
	"go-spring.org/stdlib/httpsvr"
)

// greetService implements the interface gs-http-gen derived from greet.idl.
// It receives already-bound and already-validated requests, so every method
// is business logic only.
type greetService struct{}

var _ greet.GreetService = (*greetService)(nil)

// Greet returns "Hello, <name>!"; with verbose the name is repeated once.
func (greetService) Greet(_ context.Context, req *greet.GreetReq) *greet.GreetResp {
	resp := greet.NewGreetResp()
	name := "Hi"
	if req.Name != "" {
		name = req.Name
	}
	greeting := "Hello, " + name + "!"
	if req.Verbose != nil && *req.Verbose {
		greeting = "Hello, " + name + ", " + name + "!"
	}
	resp.Greeting = &greeting
	return resp
}

// CreateOrder echoes the validated order with a deterministic id.
func (greetService) CreateOrder(_ context.Context, req *greet.CreateOrderReq) *greet.OrderResp {
	resp := greet.NewOrderResp()
	item, count := req.Item, req.Count
	id := "ord-" + item
	resp.OrderId, resp.Item, resp.Count = &id, &item, &count
	return resp
}

// Ticks streams count events (default 3) and returns, which ends the stream.
func (greetService) Ticks(_ context.Context, req *greet.TicksReq, out chan<- *httpsvr.Event[*greet.TickEvent]) {
	count := 3
	if req.Count != nil && *req.Count > 0 {
		count = int(*req.Count)
	}
	for i := 0; i < count; i++ {
		seq, tick := int64(i), fmt.Sprintf("tick-%d", i)
		out <- httpsvr.NewEvent[*greet.TickEvent]().Event("tick").Data(&greet.TickEvent{Seq: &seq, Tick: &tick})
	}
}

// requestErrorPrefixes are the explanations httpsvr wraps a request-side
// failure with — a body that does not decode, a parameter that does not bind,
// a rule that does not validate. The errors carry no type, so the message is
// the only seam.
var requestErrorPrefixes = []string{
	"read body error", "body too large", "json decode error", "decode json error",
	"decode form error", "bind fields error", "validate error",
}

// isRequestError reports whether err was caused by the request rather than by
// the service.
func isRequestError(err error) bool {
	msg := err.Error()
	for _, p := range requestErrorPrefixes {
		if strings.HasPrefix(msg, p) {
			return true
		}
	}
	return false
}

func init() {
	// httpsvr's default ErrorHandler answers every failure with 500 and plain
	// text. A request that does not decode, bind or validate is the caller's
	// mistake: answer it 400 with a JSON body, and keep 500 for the rest.
	httpsvr.ErrorHandler = func(_ *http.Request, w http.ResponseWriter, err error) {
		status := http.StatusInternalServerError
		if isRequestError(err) {
			status = http.StatusBadRequest
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(status)
		_, _ = fmt.Fprintf(w, `{"error":%q}`, err.Error())
	}

	gs.Provide(func() StarterHertz.Server { return apiServer{} }).Name("api")
}

// apiServer mounts this example's routes on a server built by NewInstance.
type apiServer struct{}

func (apiServer) Build(ctx context.Context, name string, config StarterHertz.Config, runtime *inbound.Runtime) (*StarterHertz.Instance, error) {
	s, err := StarterHertz.NewInstance(config)
	if err != nil {
		return nil, err
	}
	// Routers is the generator's output: one entry per IDL rpc, bound to
	// the service above. Mounting it is the only line that knows about hertz.
	routers := greet.Routers(&greetService{}, router.NewRequestContext)
	if err := router.Mount(s.Hertz, routers); err != nil {
		return nil, err
	}
	return s, nil
}

func main() {
	smoke.Main(func() {
		smoke.WaitReady(appBase, 5*time.Second)
		runTest()
	}, "curl -i http://127.0.0.1:8057/greet/Ada ; curl -i -X POST -d '{\"item\":\"book\",\"count\":2}' http://127.0.0.1:8057/orders")
}

const appBase = "http://127.0.0.1:8057"

// runTest asserts the routes the IDL declared, including the validation and
// the stream the generator produced; a wrong answer exits non-zero.
func runTest() {
	// Path parameter, bound by the generated code.
	smoke.Get(appBase + "/greet/Ada").AssertStatus(http.StatusOK).AssertBody(`{"greeting":"Hello, Ada!"}`)

	// Query parameter, bound by the generated code.
	smoke.Get(appBase + "/greet/Ada?verbose=true").AssertStatus(http.StatusOK).
		AssertBody(`{"greeting":"Hello, Ada, Ada!"}`)

	// Validation came from the IDL: a name longer than 32 characters is
	// rejected before the handler, and the handler has no check for it.
	longName := smoke.Get(appBase + "/greet/" + strings.Repeat("a", 33)).AssertStatus(http.StatusBadRequest).Body
	if !strings.Contains(longName, "Name") {
		smoke.Fail("body %s does not name the Name field", longName)
	}

	// JSON body: the valid case reaches the handler...
	order := func(body string) smoke.Resp { return smoke.Post(appBase+"/orders", "application/json", body) }
	resp := order(`{"item":"book","count":2}`).AssertStatus(http.StatusOK)
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		smoke.Fail("Content-Type %q, want application/json", ct)
	}
	resp.AssertBody(`{"order_id":"ord-book","item":"book","count":2}`)

	// ...and a rule the IDL declared is enforced without handler code.
	tooMany := order(`{"item":"book","count":101}`).AssertStatus(http.StatusBadRequest).Body
	if !strings.Contains(tooMany, "CreateOrderReq.Count") {
		smoke.Fail("body %s does not name CreateOrderReq.Count", tooMany)
	}
	// A missing required field is caught one step earlier, while decoding.
	noCount := order(`{"item":"book"}`).AssertStatus(http.StatusBadRequest).Body
	if !strings.Contains(noCount, `missing required field \"count\"`) {
		smoke.Fail("body %s does not name count", noCount)
	}

	// The SSE rpc: three events by default, five on request.
	_, events, _ := smoke.Stream(appBase + "/ticks")
	assertEqual(fmt.Sprint(len(events)), "3", "default tick count")
	for i, e := range events {
		assertEqual(e, fmt.Sprintf(`{"seq":%d,"tick":"tick-%d"}`, i, i), fmt.Sprintf("tick event %d", i))
	}
	_, events, _ = smoke.Stream(appBase + "/ticks?count=5")
	assertEqual(fmt.Sprint(len(events)), "5", "requested tick count")

	// The marker check.sh greps: a green exit alone would also cover a process
	// that shut down before the assertions ran.
	fmt.Println("SMOKE OK")
}

func assertEqual(got, want, what string) {
	if got != want {
		smoke.Fail("%s: got %q want %q", what, got, want)
	}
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
