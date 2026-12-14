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
// generated GreetService and mounts the routers on echo through a small
// adapter — the only echo-specific code in the example. The app self-asserts
// each behavior and exits non-zero on failure.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/labstack/echo/v4"
	"go-spring.org/gs-http-gen/lib/pathidl"
	"go-spring.org/spring/gs"
	StarterEcho "go-spring.org/starter-echo"
	"go-spring.org/stdlib/httpsvr"

	greet "go-spring.org/starter-echo/examples/idl/idl/gen"
)

func init() {
	gs.Provide(func() StarterEcho.RegisterFunc {
		return func(name string, s *StarterEcho.Server) error {
			// The generated Routers are framework-agnostic: a method, a path
			// pattern and a plain http.HandlerFunc. Mounting them is all the
			// adapter below does.
			return mount(s.Echo(), greet.Routers(&greetService{}, newRequestContext))
		}
	}).Caller(1)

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

// echoContextKey is how mount hands the echo context to newRequestContext:
// through the request's context, which is the only thing a router handler
// receives.
type echoContextKey struct{}

// echoRequestContext adapts an echo request to the RequestContext the
// generated code reads its path parameters through.
type echoRequestContext struct {
	c echo.Context
}

func (rc echoRequestContext) Request() *http.Request              { return rc.c.Request() }
func (rc echoRequestContext) ResponseWriter() http.ResponseWriter { return rc.c.Response().Writer }

// PathValue reads the echo path parameter the route matched.
func (rc echoRequestContext) PathValue(name string) string { return rc.c.Param(name) }

// newRequestContext is the factory the generated Routers call for every
// request. A generated handler stores the returned value on the request's
// context before it runs, and that is where its Bind looks for path
// parameters — so the value must carry the echo context mount put there.
func newRequestContext(r *http.Request, _ http.ResponseWriter) httpsvr.RequestContext {
	c, _ := r.Context().Value(echoContextKey{}).(echo.Context)
	return echoRequestContext{c: c}
}

// mount registers every generated router on the engine. For each request it
// attaches the echo context to the request and hands the generated handler
// the raw response writer, so what the generated code writes is exactly what
// goes on the wire.
func mount(e *echo.Echo, routers []httpsvr.Router) error {
	for _, r := range routers {
		pattern, err := toEchoPath(r.Pattern)
		if err != nil {
			return fmt.Errorf("convert pattern %q: %w", r.Pattern, err)
		}
		e.Add(r.Method, pattern, func(c echo.Context) error {
			req := c.Request().WithContext(context.WithValue(c.Request().Context(), echoContextKey{}, c))
			r.Handler(c.Response().Writer, req)
			return nil
		})
	}
	return nil
}

// toEchoPath converts a pathidl pattern into an echo route: "/greet/{name}"
// becomes "/greet/:name" and a wildcard "{*path}" becomes "*".
func toEchoPath(pattern string) (string, error) {
	segs, err := pathidl.Parse(pattern)
	if err != nil {
		return "", err
	}
	var sb strings.Builder
	for _, s := range segs {
		sb.WriteString("/")
		switch s.Type {
		case pathidl.Static:
			sb.WriteString(s.Value)
		case pathidl.Param:
			sb.WriteString(":" + s.Value)
		case pathidl.Wildcard:
			sb.WriteString("*" + s.Value)
		default:
			return "", fmt.Errorf("unsupported segment %q in %q", s.Value, pattern)
		}
	}
	return sb.String(), nil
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
	gs.RunSmoke(func() {
		time.Sleep(500 * time.Millisecond)
		runTest()
	}, "curl -i http://127.0.0.1:8044/greet/Ada")
}

const appBase = "http://127.0.0.1:8044"

// runTest asserts the three IDL endpoints and the validation the IDL
// declares; fail exits non-zero.
func runTest() {
	// Path parameter bound from the route the IDL declares.
	resp, body := do(http.MethodGet, appBase+"/greet/Ada", "")
	assertStatus(resp, http.StatusOK)
	assertBody(body, `{"greeting":"Hello, Ada!"}`)

	// Query parameter bound by the IDL.
	resp, body = do(http.MethodGet, appBase+"/greet/Ada?verbose=true", "")
	assertStatus(resp, http.StatusOK)
	assertBody(body, `{"greeting":"Hello, Ada, Ada!"}`)

	// JSON body decoded and validated by the generated code, then answered.
	resp, body = do(http.MethodPost, appBase+"/orders", `{"item":"book","count":2}`)
	assertStatus(resp, http.StatusOK)
	assertBody(body, `{"order_id":"ord-book","item":"book","count":2}`)

	// count=101 breaks the IDL's validate rule, so the request is rejected
	// before the handler runs: no handler code validated anything. The
	// generated message names the Go field (CreateOrderReq.Count), not the
	// wire name.
	resp, body = do(http.MethodPost, appBase+"/orders", `{"item":"book","count":101}`)
	assertStatus(resp, http.StatusBadRequest)
	if !strings.Contains(strings.ToLower(string(body)), "count") {
		fail("count=101: body %s does not name the field", body)
	}

	// A missing required field is rejected the same way.
	resp, body = do(http.MethodPost, appBase+"/orders", `{"item":"book"}`)
	assertStatus(resp, http.StatusBadRequest)
	if !strings.Contains(strings.ToLower(string(body)), "count") {
		fail("missing count: body %s does not name the field", body)
	}

	// A path parameter the IDL bounds is validated too.
	resp, body = do(http.MethodGet, appBase+"/greet/"+strings.Repeat("x", 33), "")
	assertStatus(resp, http.StatusBadRequest)
	if !strings.Contains(strings.ToLower(string(body)), "name") {
		fail("long name: body %s does not name the field", body)
	}

	// The SSE endpoint declared in the IDL streams its events.
	status, contentType, events := readEvents(appBase + "/ticks?count=3")
	if status != http.StatusOK {
		fail("ticks: got status %d, want 200", status)
	}
	if !strings.HasPrefix(contentType, "text/event-stream") {
		fail("ticks: Content-Type is %q, want text/event-stream", contentType)
	}
	if len(events) != 3 {
		fail("ticks: got %d events, want 3", len(events))
	}
	for i, ev := range events {
		if want := fmt.Sprintf(`{"seq":%d,"tick":"tick-%d"}`, i, i); ev != (tickEvent{Seq: i, Tick: "tick-" + strconv.Itoa(i)}) || fmt.Sprintf(`{"seq":%d,"tick":"%s"}`, ev.Seq, ev.Tick) != want {
			fail("ticks: event %d is %+v, want %s", i, ev, want)
		}
	}

	// An explicit count is honoured.
	_, _, events = readEvents(appBase + "/ticks?count=5")
	if len(events) != 5 {
		fail("ticks: got %d events, want 5", len(events))
	}

	// The marker check.sh greps: a green exit alone would also cover a process
	// that shut down before the assertions ran.
	fmt.Println("SMOKE OK")
}

type tickEvent struct {
	Seq  int    `json:"seq"`
	Tick string `json:"tick"`
}

// do performs the request and fails on a transport error; it does not check
// the status, because some assertions here are about 400s. The client dials
// loopback directly, ignoring proxy environment variables.
func do(method, url, body string) (*http.Response, []byte) {
	var rdr io.Reader
	if body != "" {
		rdr = strings.NewReader(body)
	}
	req, err := http.NewRequest(method, url, rdr)
	if err != nil {
		fail("build request %s: %v", url, err)
	}
	if body != "" {
		req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	}
	resp, err := client.Do(req)
	if err != nil {
		fail("request %s: %v", url, err)
	}
	b, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	return resp, b
}

// readEvents performs one request, reads the body to EOF and parses the SSE
// data lines. The client's timeout is what turns a stream that never ends
// into a failure.
func readEvents(url string) (status int, contentType string, events []tickEvent) {
	resp, err := client.Get(url)
	if err != nil {
		fail("request %s: %v", url, err)
	}
	defer resp.Body.Close()
	sc := bufio.NewScanner(resp.Body)
	for sc.Scan() {
		line := sc.Text()
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		var ev tickEvent
		if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &ev); err != nil {
			fail("event %q is not a tick: %v", line, err)
		}
		events = append(events, ev)
	}
	if err := sc.Err(); err != nil {
		fail("read %s: the stream did not end cleanly: %v", url, err)
	}
	return resp.StatusCode, resp.Header.Get(echo.HeaderContentType), events
}

func assertStatus(resp *http.Response, want int) {
	if resp.StatusCode != want {
		fail("status: got %d, want %d", resp.StatusCode, want)
	}
}

func assertBody(got []byte, want string) {
	if strings.TrimSpace(string(got)) != want {
		fail("unexpected body: got %s want %s", got, want)
	}
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "FAIL: "+format+"\n", args...)
	os.Exit(1)
}

var client = &http.Client{Transport: &http.Transport{Proxy: nil}, Timeout: 10 * time.Second}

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
