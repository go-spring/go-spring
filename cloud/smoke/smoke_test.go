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

package smoke

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"go-spring.org/stdlib/testing/assert"
)

// catch runs f with the process exit turned into a panic and stderr captured,
// so a failing answer can be asserted without ending the test binary.
func catch(t *testing.T, f func()) (code int, stderr string) {
	t.Helper()
	r, w, err := os.Pipe()
	assert.That(t, err).Nil()
	oldExit, oldStderr := exit, os.Stderr
	exit = func(c int) { panic(c) }
	os.Stderr = w
	defer func() {
		exit, os.Stderr = oldExit, oldStderr
		_ = w.Close()
		out, _ := io.ReadAll(r)
		_ = r.Close()
		stderr = string(out)
		if p := recover(); p != nil {
			code = p.(int)
		}
	}()
	f()
	return 0, ""
}

func TestGet(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, " pong \n")
	}))
	defer srv.Close()

	resp := Get(srv.URL)
	assert.That(t, resp.Method).Equal(http.MethodGet)
	assert.That(t, resp.URL).Equal(srv.URL)
	assert.That(t, resp.Status).Equal(http.StatusOK)
	assert.That(t, resp.Body).Equal(" pong \n")
	resp.AssertStatus(http.StatusOK).AssertBody("pong")
}

func TestPost(t *testing.T) {
	var gotCT, gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotCT = r.Header.Get("Content-Type")
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		w.WriteHeader(http.StatusCreated)
	}))
	defer srv.Close()

	resp := Post(srv.URL, "application/json", `{"a":1}`).AssertStatus(http.StatusCreated)
	assert.That(t, resp.Method).Equal(http.MethodPost)
	assert.That(t, gotCT).Equal("application/json")
	assert.That(t, gotBody).Equal(`{"a":1}`)
}

func TestDoKeepsHeadersAndStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-App", "api")
		w.WriteHeader(http.StatusBadRequest)
	}))
	defer srv.Close()

	req, _ := http.NewRequest(http.MethodOptions, srv.URL, nil)
	req.Header.Set("Origin", "http://example.com")
	resp := Do(req).AssertStatus(http.StatusBadRequest)
	assert.That(t, resp.Method).Equal(http.MethodOptions)
	resp.AssertHeader("X-App", "api")

	code, stderr := catch(t, func() { resp.AssertHeader("X-App", "admin") })
	assert.That(t, code).Equal(1)
	assert.That(t, stderr).Equal("FAIL: OPTIONS " + srv.URL + ": header X-App: got \"api\" want \"admin\"\n")
}

func TestFailures(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, "boom")
	}))
	defer srv.Close()

	code, stderr := catch(t, func() { Get(srv.URL).AssertStatus(http.StatusOK) })
	assert.That(t, code).Equal(1)
	assert.That(t, strings.HasPrefix(stderr, "FAIL: GET "+srv.URL+": got status 500, want 200: boom\n")).True()

	code, stderr = catch(t, func() { Get(srv.URL).AssertBody("fine") })
	assert.That(t, code).Equal(1)
	assert.That(t, strings.HasPrefix(stderr, "FAIL: GET "+srv.URL+": unexpected body: got boom want fine\n")).True()

	// Nothing listens on a closed server: the transport error is a FAIL too.
	srv.Close()
	code, stderr = catch(t, func() { Get(srv.URL) })
	assert.That(t, code).Equal(1)
	assert.That(t, strings.HasPrefix(stderr, "FAIL: GET "+srv.URL+": ")).True()

	code, stderr = catch(t, func() { Fail("custom %d", 7) })
	assert.That(t, code).Equal(1)
	assert.That(t, stderr).Equal("FAIL: custom 7\n")
}

func TestStream(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/missing" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "event: tick\n")
		fmt.Fprint(w, "data: 1\n\n")
		w.(http.Flusher).Flush()
		time.Sleep(100 * time.Millisecond)
		fmt.Fprint(w, "data:2\n\n")
	}))
	defer srv.Close()

	resp, events, firstAfter := Stream(srv.URL)
	assert.That(t, resp.Status).Equal(http.StatusOK)
	assert.That(t, resp.Header.Get("Content-Type")).Equal("text/event-stream")
	assert.That(t, events).Equal([]string{"1", "2"})
	// The first event arrived while the server was still sleeping.
	assert.That(t, firstAfter < 100*time.Millisecond).True()

	code, stderr := catch(t, func() { Stream(srv.URL + "/missing") })
	assert.That(t, code).Equal(1)
	assert.That(t, strings.HasPrefix(stderr, "FAIL: GET "+srv.URL+"/missing: got status 404, want 200: ")).True()
}

func TestJSON(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"a":1}`)
	}))
	defer srv.Close()

	var v struct{ A int }
	Get(srv.URL).JSON(&v)
	assert.That(t, v.A).Equal(1)

	code, stderr := catch(t, func() { Get(srv.URL).JSON(&[]int{}) })
	assert.That(t, code).Equal(1)
	assert.That(t, strings.HasPrefix(stderr, "FAIL: GET "+srv.URL+": body is not JSON: ")).True()
}

func TestWaitReady(t *testing.T) {
	// The server starts answering only after a delay; WaitReady outlasts it.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound) // any answer counts as ready
	}))
	// Nothing listens on a closed server: the timeout is a FAIL.
	url := srv.URL
	srv.Close()
	code, stderr := catch(t, func() { WaitReady(url, 200*time.Millisecond) })
	assert.That(t, code).Equal(1)
	assert.That(t, strings.HasPrefix(stderr, "FAIL: GET "+url+": still failing after 200ms: ")).True()

	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()
	WaitReady(srv.URL, 2*time.Second) // a 404 is still an answer
}

func TestAssertPortClosed(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	assert.That(t, err).Nil()
	WaitPort(ln.Addr().String(), 2*time.Second)
	code, stderr := catch(t, func() { AssertPortClosed(ln.Addr().String()) })
	assert.That(t, code).Equal(1)
	assert.That(t, stderr).Equal("FAIL: " + ln.Addr().String() + " still accepts connections after shutdown\n")
	_ = ln.Close()
	AssertPortClosed(ln.Addr().String())
}

func TestHexID(t *testing.T) {
	assert.That(t, len(HexID(16))).Equal(32)
	assert.That(t, len(HexID(8))).Equal(16)
	assert.That(t, HexID(16)).NotEqual(HexID(16))
	for _, c := range HexID(8) {
		assert.That(t, strings.ContainsRune("0123456789abcdef", c)).True()
	}
}

// asStartDoes and asRunDoes reproduce the two calls between the example and
// callSite: the example calls Run, Run calls start, start calls callSite.
func asStartDoes() (string, int) { return callSite() }
func asRunDoes() (string, int)   { return asStartDoes() }

func TestCallSite(t *testing.T) {
	_, file, line, _ := runtime.Caller(0)
	wantLine := line + 2 // the line asRunDoes is called on, two below
	gotFile, gotLine := asRunDoes()
	assert.That(t, gotFile).Equal(file)
	assert.That(t, gotLine).Equal(wantLine)
}

func TestChdirTo(t *testing.T) {
	before, err := os.Getwd()
	assert.That(t, err).Nil()
	t.Cleanup(func() { _ = os.Chdir(before) })
	_, file, _, _ := runtime.Caller(0)
	dir := filepath.Dir(file)

	chdirTo(dir)
	after, err := os.Getwd()
	assert.That(t, err).Nil()
	assert.That(t, after).Equal(dir)

	// A binary run where its source directory does not exist keeps the
	// working directory it was started in.
	chdirTo(filepath.Join(dir, "no-such-dir"))
	after, err = os.Getwd()
	assert.That(t, err).Nil()
	assert.That(t, after).Equal(dir)
}

type testEndpoints struct {
	JaegerAddr string `value:"${jaeger.addr:=http://127.0.0.1:16686}"`
}

func TestTestCall(t *testing.T) {
	// A test that takes only a context gets a root one.
	var ran bool
	var got context.Context
	fn, args := testCall(func(ctx context.Context) { ran = true; got = ctx }, "main.go", 7)
	fn.Call(args)
	assert.That(t, len(args)).Equal(1)
	assert.That(t, ran).True()
	assert.That(t, got).Equal(context.Background())

	// A test that takes a struct too gets a fresh one; what it needs are fields.
	var ep *testEndpoints
	fn, args = testCall(func(ctx context.Context, e *testEndpoints) { ep = e }, "main.go", 7)
	fn.Call(args)
	assert.That(t, len(args)).Equal(2)
	assert.That(t, ep).Equal(args[1].Interface())

	var nilFunc func(context.Context)
	for _, c := range []struct {
		name string
		test any
		want string
	}{
		{"nil", nil, "FAIL: smoke.Run requires func(context.Context) or func(context.Context, *Struct), got <nil>\n"},
		{"not a function", 42, "FAIL: smoke.Run requires func(context.Context) or func(context.Context, *Struct), got int\n"},
		{"nil function", nilFunc, "FAIL: smoke.Run requires a non-nil function\n"},
		{"no context", func() {}, "FAIL: smoke.Run requires context.Context as the first parameter, got func()\n"},
		{"context not first", func(*testEndpoints, context.Context) {}, "FAIL: smoke.Run requires context.Context as the first parameter, got func(*smoke.testEndpoints, context.Context)\n"},
		{"value parameter", func(context.Context, int) {}, "FAIL: smoke.Run requires func(context.Context) or func(context.Context, *Struct), got func(context.Context, int)\n"},
		{"pointer to a value", func(context.Context, *int) {}, "FAIL: smoke.Run requires func(context.Context) or func(context.Context, *Struct), got func(context.Context, *int)\n"},
		{"two structs", func(context.Context, *testEndpoints, *testOther) {}, "FAIL: smoke.Run requires func(context.Context) or func(context.Context, *Struct), got func(context.Context, *smoke.testEndpoints, *smoke.testOther)\n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			code, stderr := catch(t, func() { testCall(c.test, "main.go", 7) })
			assert.That(t, code).Equal(1)
			assert.That(t, stderr).Equal(c.want)
		})
	}
}

type testOther struct{}

func TestUntilAndRetry(t *testing.T) {
	n := 0
	Until(func() bool { n++; return n == 3 }, 2*time.Second, "counter to reach 3")
	assert.That(t, n).Equal(3)

	tries := 0
	Retry(func() error {
		tries++
		if tries < 3 {
			return errors.New("not yet")
		}
		return nil
	}, 2*time.Second, "call greet")
	assert.That(t, tries).Equal(3)

	code, stderr := catch(t, func() { Until(func() bool { return false }, 120*time.Millisecond, "bean wired") })
	assert.That(t, code).Equal(1)
	assert.That(t, stderr).Equal("FAIL: bean wired: not reached within 120ms\n")

	code, stderr = catch(t, func() {
		Retry(func() error { return errors.New("connection refused") }, 120*time.Millisecond, "call greet")
	})
	assert.That(t, code).Equal(1)
	assert.That(t, stderr).Equal("FAIL: call greet: still failing after 120ms: connection refused\n")
}

func TestWithoutProperties(t *testing.T) {
	t.Setenv("GS_ARGS_PREFIX", "")
	args := []string{"-manual", "-D", "spring.a=1", "-Dspring.b=2", "--", "pos"}
	assert.That(t, withoutProperties(args)).Equal([]string{"-manual", "--", "pos"})

	t.Setenv("GS_ARGS_PREFIX", "-P")
	assert.That(t, withoutProperties([]string{"-P", "spring.a=1", "-D", "keep"})).Equal([]string{"-D", "keep"})
}
