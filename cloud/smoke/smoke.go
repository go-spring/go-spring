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

// Package smoke runs an example's self-test. Run starts the example and
// hands control to a function that calls the example's own routes through
// Get, Post and Do; a wrong answer ends the process with a non-zero exit,
// which the example's check.sh reports.

package smoke

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"syscall"
	"time"

	"go-spring.org/log"
	"go-spring.org/spring/gs"
)

// exit ends the process; a test swaps it.
var exit = os.Exit

// Smoke is one run of an example's smoke test: the configuration the example
// hands over, if any, and the application started for the test. Build one with
// Configure; Run, the package-level function, runs one with nothing
// configured. It is to a smoke test what gs.AppStarter is to an application.
type Smoke struct {
	configure func(gs.App)
}

// Configure returns a smoke run that starts its application through cfg, the
// function gs.Configure would have been handed. cfg runs before the
// application starts, so it is where an example sets a property computed at
// run time or registers a bean created in main.
func Configure(cfg func(gs.App)) *Smoke {
	return &Smoke{configure: cfg}
}

// Run is [Smoke.Run] on a smoke run with nothing configured: the application
// starts through gs.Run.
func Run(test any, manualHint string) {
	new(Smoke).start(test, manualHint)
}

// Run runs an example's self-asserting smoke test. Call it from the example's
// main, directly: it locates that call to find the example's directory and to
// name the root bean after it. It first changes into the directory of the
// file that calls it, so conf/app.properties is found wherever the example is
// started from, then parses the example's flags and starts the application.
// Run blocks, so test runs in its own goroutine bootDelay later; when test
// returns, Run prints "SMOKE OK" and
// the process is sent SIGTERM, which Run's signal handler turns into a
// graceful shutdown and a zero exit code. That status is what the example's
// check.sh reads: it is non-zero when test fails (Fail ends the process), when
// the application fails to start, and when a server fails after it is ready.
//
// test takes a context first, always; a test that takes anything else takes
// one struct after it:
//
//	func(ctx context.Context)   waits for whatever else it needs itself: the
//	                             servers may still be starting when it runs.
//	func(ctx context.Context, ts *Struct)
//	                             like the test object of gs.RunTest: Run
//	                             creates the struct, registers it as a root
//	                             bean and lets the container inject its
//	                             fields — bound values included — then calls
//	                             test with it. Failure to wire it is a start
//	                             failure.
//
// The context is a plain root: a test is a path of its own, so what it logs
// is not attached to any request or trigger. Anything the test starts that
// outlives it derives its context from this one.
//
// A test with nothing to assert returns at once, or never returns when the
// example is a server that another example calls: the process then runs until
// something else stops it.
//
// -manual skips test and keeps the application running for interactive
// verification, printing manualHint after "Server is running. " so the
// example can point at its own URLs. Go-Spring command-line properties
// ("-D key=value") pass through to the application unchanged.
func (s *Smoke) Run(test any, manualHint string) {
	s.start(test, manualHint)
}

// start is the body of both entries. Each of them is one frame below the
// example's main, so callSite looks the same distance up from here for both.
func (s *Smoke) start(test any, manualHint string) {
	file, line := callSite()
	chdirTo(filepath.Dir(file))
	manual := flag.Bool("manual", false, "run in manual verification mode (server stays up)")
	_ = flag.CommandLine.Parse(withoutProperties(os.Args[1:]))

	// Unset env vars that leak from the developer shell so runs are reproducible
	// and consistent with sibling examples.
	_ = os.Unsetenv("_")
	_ = os.Unsetenv("TERM")
	_ = os.Unsetenv("TERM_SESSION_ID")

	if *manual {
		fmt.Println("=== Manual verification mode ===")
		fmt.Println("Server is running. " + manualHint)
		fmt.Println("Press Ctrl+C to stop.")
	} else {
		fn, args := testCall(test, file, line)
		go func() {
			time.Sleep(bootDelay)
			fn.Call(args)
			fmt.Println("SMOKE OK")
			// Through Run's signal handler, so the application shuts down
			// gracefully instead of being killed.
			_ = syscall.Kill(os.Getpid(), syscall.SIGTERM)
		}()
	}
	if s.configure != nil {
		gs.Configure(s.configure).Run()
	} else {
		gs.Run()
	}
}

// callSite reports the file and line of the example's call to Run: three
// frames up, past this function, past start and past whichever Run the
// example called.
func callSite() (file string, line int) {
	_, file, line, ok := runtime.Caller(3)
	if !ok {
		Fail("locate the caller's source file")
	}
	return file, line
}

// ctxType is the type a test declares first; Run requires it.
var ctxType = reflect.TypeFor[context.Context]()

// testCall checks test and returns it with the arguments Run calls it with:
// a context first, which every test takes, and then, when it takes one, a
// fresh value of its struct, registered as a root bean at the file and line
// that called Run, so the wiring log names the example and not this package.
func testCall(test any, file string, line int) (reflect.Value, []reflect.Value) {
	if test == nil {
		Fail("smoke.Run requires func(context.Context) or func(context.Context, *Struct), got <nil>")
	}
	fn := reflect.ValueOf(test)
	ft := fn.Type()
	if ft.Kind() != reflect.Func {
		Fail("smoke.Run requires func(context.Context) or func(context.Context, *Struct), got %s", ft)
	}
	if fn.IsNil() {
		Fail("smoke.Run requires a non-nil function")
	}
	if ft.NumIn() == 0 || ft.In(0) != ctxType {
		Fail("smoke.Run requires context.Context as the first parameter, got %s", ft)
	}
	// A test has no fields of its own to log under: what it logs is its own
	// path, so its context is a plain root.
	args := []reflect.Value{reflect.ValueOf(log.RootFields())}
	if ft.NumIn() == 1 {
		return fn, args
	}
	t := ft.In(1)
	if ft.NumIn() > 2 || t.Kind() != reflect.Pointer || t.Elem().Kind() != reflect.Struct {
		Fail("smoke.Run requires func(context.Context) or func(context.Context, *Struct), got %s", ft)
	}
	obj := reflect.New(t.Elem())
	gs.Provide(obj.Interface()).As[gs.Rooter]().SetFileLine(file, line)
	return fn, append(args, obj)
}

// bootDelay is how long Run lets the application start before it runs the
// test. gs has no signal for "the servers are up", and a server can report
// readiness before it binds its port, so a fixed wait is what it takes.
const bootDelay = 500 * time.Millisecond

// withoutProperties drops the Go-Spring command-line properties ("-D key=value"
// or "-Dkey=value") from args. The config layer reads them from os.Args
// itself; the flag package would reject them, since -D is not a flag Run
// defines. GS_ARGS_PREFIX overrides the prefix, as it does for the config
// layer.
func withoutProperties(args []string) []string {
	prefix := "-D"
	if s := strings.TrimSpace(os.Getenv("GS_ARGS_PREFIX")); s != "" {
		prefix = s
	}
	kept := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		if args[i] == prefix {
			i++ // the value that follows is the property, not a flag either
			continue
		}
		if strings.HasPrefix(args[i], prefix) {
			continue
		}
		kept = append(kept, args[i])
	}
	return kept
}

// Resp is one answer from the server under test, with the body fully read.
// Method and URL name the request, so a failing assertion can say which.
type Resp struct {
	Method string
	URL    string
	Status int
	Header http.Header
	Body   string
}

// Get fetches url. Only a transport error ends the process; any status code
// is returned for AssertStatus to judge.
func Get(url string) Resp {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		Fail("build GET %s: %v", url, err)
	}
	return Do(req)
}

// Post sends body to url with contentType; see Get for the failure behavior.
func Post(url, contentType, body string) Resp {
	req, err := http.NewRequest(http.MethodPost, url, strings.NewReader(body))
	if err != nil {
		Fail("build POST %s: %v", url, err)
	}
	req.Header.Set("Content-Type", contentType)
	return Do(req)
}

// Do sends req, built by the caller when a request needs a method or headers
// Get and Post do not offer; see Get for the failure behavior.
func Do(req *http.Request) Resp {
	resp, err := http.DefaultClient.Do(req) //nolint:gosec // the example dials its own server
	if err != nil {
		Fail("%s %s: %v", req.Method, req.URL, err)
	}
	b, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if err != nil {
		Fail("%s %s: read body: %v", req.Method, req.URL, err)
	}
	return Resp{
		Method: req.Method,
		URL:    req.URL.String(),
		Status: resp.StatusCode,
		Header: resp.Header,
		Body:   string(b),
	}
}

// AssertStatus ends the process unless the status code is want.
func (r Resp) AssertStatus(want int) Resp {
	if r.Status != want {
		Fail("%s %s: got status %d, want %d: %s", r.Method, r.URL, r.Status, want, r.Body)
	}
	return r
}

// AssertBody ends the process unless the body, trimmed, equals want.
func (r Resp) AssertBody(want string) Resp {
	if got := strings.TrimSpace(r.Body); got != want {
		Fail("%s %s: unexpected body: got %s want %s", r.Method, r.URL, got, want)
	}
	return r
}

// AssertHeader ends the process unless header name equals want.
func (r Resp) AssertHeader(name, want string) Resp {
	if got := r.Header.Get(name); got != want {
		Fail("%s %s: header %s: got %q want %q", r.Method, r.URL, name, got, want)
	}
	return r
}

// Stream fetches url and reads its server-sent-events body to EOF. It returns
// the response, the data lines of the events in order, and how long after the
// request the first event arrived — what tells a stream flushed per event
// from one buffered until the handler returns. A client of its own gives up
// after 10s, so a stream that never ends fails instead of hanging. Only a
// transport error or a non-200 answer ends the process.
func Stream(url string) (resp Resp, events []string, firstAfter time.Duration) {
	client := &http.Client{Timeout: 10 * time.Second}
	start := time.Now()
	res, err := client.Get(url) //nolint:gosec // the example dials its own server
	if err != nil {
		Fail("GET %s: %v", url, err)
	}
	resp.Method, resp.URL, resp.Status, resp.Header = http.MethodGet, url, res.StatusCode, res.Header
	if res.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(res.Body)
		_ = res.Body.Close()
		resp.Body = string(b)
		Fail("GET %s: got status %d, want 200: %s", url, res.StatusCode, b)
	}
	sc := bufio.NewScanner(res.Body)
	for sc.Scan() {
		// Both "data:x" and "data: x" are valid on the wire; other lines
		// (event:, id:, blanks) carry nothing the examples compare.
		if line, ok := strings.CutPrefix(sc.Text(), "data:"); ok {
			if len(events) == 0 {
				firstAfter = time.Since(start)
			}
			events = append(events, strings.TrimSpace(line))
		}
	}
	// Scan returns false at EOF; a read error means the stream broke.
	if err := sc.Err(); err != nil {
		Fail("GET %s: stream ended with %v", url, err)
	}
	_ = res.Body.Close()
	return resp, events, firstAfter
}

// JSON unmarshals the body into v; a body that is not JSON ends the process.
func (r Resp) JSON(v any) Resp {
	if err := json.Unmarshal([]byte(r.Body), v); err != nil {
		Fail("%s %s: body is not JSON: %v: %s", r.Method, r.URL, err, r.Body)
	}
	return r
}

// Until polls cond every 50ms and ends the process if it is still false
// after timeout; what names the condition in that message. It is for a state
// only the example can observe — a registry entry, a counter, a bean wired —
// where WaitReady and WaitPort do not apply.
func Until(cond func() bool, timeout time.Duration, what string) {
	start := time.Now()
	for !cond() {
		if time.Since(start) > timeout {
			Fail("%s: not reached within %s", what, timeout)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// Retry calls fn every 50ms until it returns nil and ends the process with
// the last error if it still fails after timeout; what names the call in
// that message. It is for a call that fails while the server is still
// starting, where the result is wanted afterwards: capture it in fn.
func Retry(fn func() error, timeout time.Duration, what string) {
	start := time.Now()
	for {
		err := fn()
		if err == nil {
			return
		}
		if time.Since(start) > timeout {
			Fail("%s: still failing after %s: %v", what, timeout, err)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// WaitReady polls url every 50ms until the server answers — whatever the
// status, since any answer means it is listening — and ends the process if
// nothing answers within timeout. It replaces the fixed sleep an example
// would otherwise need before calling its own routes.
func WaitReady(url string, timeout time.Duration) {
	client := &http.Client{Timeout: 2 * time.Second}
	Retry(func() error {
		resp, err := client.Get(url) //nolint:gosec // the example dials its own server
		if err == nil {
			_ = resp.Body.Close()
		}
		return err
	}, timeout, "GET "+url)
}

// WaitPort polls addr every 50ms until it accepts a TCP connection and ends
// the process if it does not within timeout. It is WaitReady for servers that
// speak no HTTP, and what an example calls before opening a stream, since a
// client whose server is still binding fails its first call.
func WaitPort(addr string, timeout time.Duration) {
	Retry(func() error {
		conn, err := net.DialTimeout("tcp", addr, 200*time.Millisecond)
		if err == nil {
			_ = conn.Close()
		}
		return err
	}, timeout, addr)
}

// AssertPortClosed ends the process if addr still accepts a TCP connection,
// which after a graceful shutdown it must not.
func AssertPortClosed(addr string) {
	conn, err := net.DialTimeout("tcp", addr, time.Second)
	if err == nil {
		_ = conn.Close()
		Fail("%s still accepts connections after shutdown", addr)
	}
}

// HexID returns n random bytes as lowercase hex: 16 for a W3C trace id, 8 for
// a span id, any other length a test needs.
func HexID(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		Fail("generate id: %v", err)
	}
	return hex.EncodeToString(b)
}

// chdirTo changes into dir, the directory of the file that calls Run,
// through the file name the compiler recorded. That relies on Run being
// called directly from the example's main.go, and on the binary not being
// built with -trimpath, which strips the directory from that name.
// A binary run elsewhere — built on the host, started in a container that
// mounts the example at another path and sets the working directory itself —
// keeps the working directory it was started in.
func chdirTo(dir string) {
	if _, err := os.Stat(dir); err != nil {
		return
	}
	if err := os.Chdir(dir); err != nil {
		Fail("chdir to %s: %v", dir, err)
	}
	fmt.Println(dir)
}

// Fail prints "FAIL: " and the formatted message to stderr, then ends the
// process with exit code 1.
func Fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "FAIL: "+format+"\n", args...)
	exit(1)
}
