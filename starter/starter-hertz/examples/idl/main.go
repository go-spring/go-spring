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
// GreetService and mounts the routers through the hertz bridge in
// hertzidl.go; no handler parses a parameter or checks a rule by hand. The app
// self-asserts the generated routes and exits non-zero on failure.
package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"go-spring.org/spring/gs"
	StarterHertz "go-spring.org/starter-hertz"
	"go-spring.org/stdlib/httpsvr"

	greet "go-spring.org/starter-hertz/examples/idl/idl/gen"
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

	gs.Provide(func() StarterHertz.RegisterFunc {
		return func(_ string, s *StarterHertz.Server) error {
			// Routers is the generator's output: one entry per IDL rpc, bound
			// to the service above. newRequestContext is the only argument
			// that knows about hertz.
			mountRouters(s.Hertz(), greet.Routers(&greetService{}, newRequestContext))
			return nil
		}
	}).Caller(1)
}

func main() {
	gs.RunSmoke(func() {
		time.Sleep(500 * time.Millisecond)
		runTest()
	}, "curl -i http://127.0.0.1:8057/greet/Ada ; curl -i -X POST -d '{\"item\":\"book\",\"count\":2}' http://127.0.0.1:8057/orders")
}

const appBase = "http://127.0.0.1:8057"

// runTest asserts the routes the IDL declared, including the validation and
// the stream the generator produced; fail exits non-zero.
func runTest() {
	// Path parameter, bound by the generated code.
	_, body := get("/greet/Ada", http.StatusOK)
	assertBody(body, `{"greeting":"Hello, Ada!"}`)

	// Query parameter, bound by the generated code.
	_, body = get("/greet/Ada?verbose=true", http.StatusOK)
	assertBody(body, `{"greeting":"Hello, Ada, Ada!"}`)

	// Validation came from the IDL: a name longer than 32 characters is
	// rejected before the handler, and the handler has no check for it.
	_, body = get("/greet/"+strings.Repeat("a", 33), http.StatusBadRequest)
	if !strings.Contains(body, "Name") {
		fail("GET /greet/<33 chars>: body %s does not name the Name field", body)
	}

	// JSON body: the valid case reaches the handler...
	resp, body := post(`{"item":"book","count":2}`, http.StatusOK)
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		fail("POST /orders: Content-Type %q, want application/json", ct)
	}
	assertBody(body, `{"order_id":"ord-book","item":"book","count":2}`)

	// ...and a rule the IDL declared is enforced without handler code.
	_, body = post(`{"item":"book","count":101}`, http.StatusBadRequest)
	if !strings.Contains(body, "CreateOrderReq.Count") {
		fail("POST /orders count=101: body %s does not name CreateOrderReq.Count", body)
	}
	_, body = post(`{"item":"book"}`, http.StatusBadRequest)
	// A missing required field is caught one step earlier, while decoding.
	if !strings.Contains(body, `missing required field \"count\"`) {
		fail("POST /orders missing count: body %s does not name count", body)
	}

	// The SSE rpc: three events by default, five on request.
	_, events := stream("/ticks")
	assertEqual(fmt.Sprint(len(events)), "3", "default tick count")
	for i, e := range events {
		assertEqual(e, fmt.Sprintf(`{"seq":%d,"tick":"tick-%d"}`, i, i), fmt.Sprintf("tick event %d", i))
	}
	_, events = stream("/ticks?count=5")
	assertEqual(fmt.Sprint(len(events)), "5", "requested tick count")

	// The marker check.sh greps: a green exit alone would also cover a process
	// that shut down before the assertions ran.
	fmt.Println("SMOKE OK")
}

// get performs GET path and fails unless the status is want; the body is
// returned for the caller to inspect.
func get(path string, want int) (*http.Response, string) {
	resp, err := http.Get(appBase + path) //nolint:gosec // the example dials its own server
	if err != nil {
		fail("GET %s: %v", path, err)
	}
	return read(resp, want, "GET "+path)
}

// post sends a JSON body to /orders and fails unless the status is want.
func post(body string, want int) (*http.Response, string) {
	resp, err := http.Post(appBase+"/orders", "application/json", strings.NewReader(body)) //nolint:gosec // the example dials its own server
	if err != nil {
		fail("POST /orders %s: %v", body, err)
	}
	return read(resp, want, "POST /orders "+body)
}

func read(resp *http.Response, want int, what string) (*http.Response, string) {
	b, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != want {
		fail("%s: got status %d, want %d: %s", what, resp.StatusCode, want, b)
	}
	return resp, string(b)
}

// stream reads the SSE stream at path to EOF and returns its data lines. The
// client gives up after 10s, so a stream that never ends fails.
func stream(path string) (*http.Response, []string) {
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Get(appBase + path) //nolint:gosec // the example dials its own server
	if err != nil {
		fail("GET %s: %v", path, err)
	}
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		fail("GET %s: got status %d, want 200: %s", path, resp.StatusCode, b)
	}
	var events []string
	sc := bufio.NewScanner(resp.Body)
	for sc.Scan() {
		// Both "data:x" and "data: x" are valid on the wire.
		if line, ok := strings.CutPrefix(sc.Text(), "data:"); ok {
			events = append(events, strings.TrimPrefix(line, " "))
		}
	}
	if err := sc.Err(); err != nil {
		fail("GET %s: stream ended with %v", path, err)
	}
	_ = resp.Body.Close()
	return resp, events
}

func assertBody(got, want string) {
	if strings.TrimSpace(got) != want {
		fail("unexpected body: got %s want %s", got, want)
	}
}

func assertEqual(got, want, what string) {
	if got != want {
		fail("%s: got %q want %q", what, got, want)
	}
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "FAIL: "+format+"\n", args...)
	os.Exit(1)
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
