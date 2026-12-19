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

// Command example serves a server-sent-events stream with hertz's body
// streaming. GET /ticks emits N events and then ends the response. The
// starter only owns the listener, whose write timeout bounds the whole
// response, so a long-lived stream raises it on its own instance. The app
// self-asserts the stream and exits non-zero on failure.
package main

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"context"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/utils"
	"github.com/cloudwego/hertz/pkg/protocol/consts"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/smoke"
	StarterHertz "go-spring.org/starter-hertz"
)

const (
	tickDefault = 3
	tickMax     = 10
	tickEvery   = 50 * time.Millisecond
)

func init() {
	gs.Provide(func() StarterHertz.Server { return apiServer{} }).Name("api")
}

// apiServer mounts this example's routes on a server built by NewInstance.
type apiServer struct{}

func (apiServer) Build(ctx context.Context, name string, config StarterHertz.Config, runtime *inbound.Runtime) (*StarterHertz.Instance, error) {
	s, err := StarterHertz.NewInstance(config)
	if err != nil {
		return nil, err
	}
	s.Hertz.GET("/ticks", func(_ context.Context, c *app.RequestContext) {
		count, ok := tickCount(c)
		if !ok {
			return
		}
		// The response body is a pipe: the handler returns at once
		// with the read end set as the body stream (size -1: read to
		// EOF), and hertz forwards what it reads as it reads it. The
		// write end is fed from a goroutine, one event per write, so
		// the client sees each event as it is produced.
		pr, pw := io.Pipe()
		c.Response.Header.SetContentType("text/event-stream; charset=utf-8")
		c.Response.Header.Set("Cache-Control", "no-cache")
		// When the client goes away hertz closes the body stream; the
		// wrapper closes the write end with it, so the goroutine's
		// next write fails instead of blocking forever.
		c.SetBodyStream(&bodyStream{Reader: pr, writer: pw}, -1)
		go writeTicks(pw, count)
	})
	return s, nil
}

// writeTicks emits count events, tickEvery apart, then ends the stream.
func writeTicks(pw *io.PipeWriter, count int) {
	defer func() { _ = pw.Close() }()
	for i := 0; i < count; i++ {
		// A blank line terminates the event in the wire format.
		if _, err := fmt.Fprintf(pw, "event: tick\ndata: {\"seq\":%d,\"tick\":\"tick-%d\"}\n\n", i, i); err != nil {
			return
		}
		if i < count-1 {
			time.Sleep(tickEvery)
		}
	}
}

// bodyStream is the pipe's read end; closing it also closes the write end.
type bodyStream struct {
	io.Reader
	writer *io.PipeWriter
}

func (b *bodyStream) Close() error {
	_ = b.writer.Close()
	return nil
}

// tickCount reads ?count=, defaulting to tickDefault. Out-of-range values are
// answered with 400 and reported as not ok.
func tickCount(c *app.RequestContext) (int, bool) {
	raw := c.Query("count")
	if raw == "" {
		return tickDefault, true
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 || n > tickMax {
		c.JSON(consts.StatusBadRequest, utils.H{"error": "count must be 1.." + strconv.Itoa(tickMax)})
		return 0, false
	}
	return n, true
}

func main() {
	smoke.Main(func() {
		smoke.WaitReady(appBase, 5*time.Second)
		runTest()
	}, "curl -i 'http://127.0.0.1:8056/ticks?count=3'")
}

const appBase = "http://127.0.0.1:8056"

// runTest reads the stream as a client would and asserts its shape; a wrong
// answer exits non-zero.
func runTest() {
	// Explicit count: exactly that many events, in order, then EOF.
	resp, events, firstAfter := smoke.Stream(appBase + "/ticks?count=5")
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		smoke.Fail("Content-Type: got %q, want text/event-stream", ct)
	}
	// Flushed per event: the first event arrives long before the stream's
	// last one (5 events, 50ms apart, take at least 200ms to finish).
	if firstAfter >= 4*tickEvery {
		smoke.Fail("first event arrived after %s; events are not forwarded as they are produced", firstAfter)
	}
	if len(events) != 5 {
		smoke.Fail("count=5: got %d events, want 5: %q", len(events), events)
	}
	for i, e := range events {
		assertEqual(e, fmt.Sprintf(`{"seq":%d,"tick":"tick-%d"}`, i, i), fmt.Sprintf("event %d", i))
	}
	fmt.Printf("stream: 5 events in order, first arrived after %s\n", firstAfter.Round(time.Millisecond))

	// Default count.
	_, events, _ = smoke.Stream(appBase + "/ticks")
	assertEqual(fmt.Sprint(len(events)), "3", "default count")

	// Out of range → 400, before any event is written.
	smoke.Get(appBase + "/ticks?count=11").AssertStatus(http.StatusBadRequest).
		AssertBody(`{"error":"count must be 1..10"}`)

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
