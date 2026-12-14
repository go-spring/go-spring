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

// Command example is starter-echo's stream example: one instance serving a
// server-sent-events route through echo's own streaming API. The stream is a
// plain chunked HTTP/1.1 response, so it lives inside the starter's write
// timeout — which is why the instance raises it. The app self-asserts the
// behavior and exits non-zero on failure.
package main

import (
	"bufio"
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
	"go-spring.org/spring/gs"
	StarterEcho "go-spring.org/starter-echo"
)

// tick defaults and bounds, as query parameter count.
const (
	defaultTicks = 3
	maxTicks     = 10
	tickInterval = 50 * time.Millisecond

	// mimeTextEventStream is the server-sent-events content type; echo does
	// not export a constant for it.
	mimeTextEventStream = "text/event-stream"
)

// tick is one server-sent event's data.
type tick struct {
	Seq  int    `json:"seq"`
	Tick string `json:"tick"`
}

func init() {
	gs.Provide(func() StarterEcho.RegisterFunc {
		return func(name string, s *StarterEcho.Server) error {
			s.Echo().GET("/ticks", ticks)
			return nil
		}
	}).Caller(1)
}

// ticks streams count events, each written and flushed as it is produced, and
// then returns, which ends the response. Echo's c.Stream copies a ready-made
// io.Reader into the response without flushing between reads, and this echo
// has no c.SSEvent, so a live stream is written straight to the response and
// flushed per event — an `event:` line and a `data:` line per tick, the frame
// c.SSEvent would have produced. That is what makes the client see each event
// when it is produced rather than when the handler finishes.
func ticks(c echo.Context) error {
	count := defaultTicks
	if v := c.QueryParam("count"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > maxTicks {
			return echo.NewHTTPError(http.StatusBadRequest,
				map[string]any{"error": "count must be 1.." + strconv.Itoa(maxTicks)})
		}
		count = n
	}
	res := c.Response()
	res.Header().Set(echo.HeaderContentType, mimeTextEventStream)
	res.Header().Set(echo.HeaderCacheControl, "no-cache")
	res.WriteHeader(http.StatusOK)
	res.Flush()
	for i := 0; i < count; i++ {
		time.Sleep(tickInterval)
		data, _ := json.Marshal(tick{Seq: i, Tick: "tick-" + strconv.Itoa(i)})
		// A write error means the client went away: stop streaming.
		if _, err := fmt.Fprintf(res, "event: tick\ndata: %s\n\n", data); err != nil {
			return nil
		}
		res.Flush()
	}
	return nil
}

func main() {
	gs.RunSmoke(func() {
		time.Sleep(500 * time.Millisecond)
		runTest()
	}, "curl -i 'http://127.0.0.1:8043/ticks?count=3'")
}

const appBase = "http://127.0.0.1:8043"

// runTest reads the stream as a client would and asserts its shape; fail
// exits non-zero.
func runTest() {
	// Five requested events arrive in order, and the stream then ends.
	resp, events, firstAfter := readEvents(appBase + "/ticks?count=5")
	if resp.StatusCode != http.StatusOK {
		fail("count=5: got status %d, want 200", resp.StatusCode)
	}
	if !strings.HasPrefix(resp.Header.Get(echo.HeaderContentType), mimeTextEventStream) {
		fail("count=5: Content-Type is %q, want %s", resp.Header.Get(echo.HeaderContentType), mimeTextEventStream)
	}
	if len(events) != 5 {
		fail("count=5: got %d events, want 5: %q", len(events), events)
	}
	for i, e := range events {
		if want := fmt.Sprintf(`{"seq":%d,"tick":"tick-%d"}`, i, i); fmt.Sprintf(`{"seq":%d,"tick":"%s"}`, e.Seq, e.Tick) != want {
			fail("event %d is %q, want %s", i, e, want)
		}
	}

	// Flushed per event: the first event arrives long before the stream's
	// last one is due, so events were not buffered until the handler ended.
	if firstAfter > tickInterval*(5-1)/2 {
		fail("first event arrived after %s; events are buffered, not flushed", firstAfter)
	}

	// The default is three events.
	_, events, _ = readEvents(appBase + "/ticks")
	if len(events) != 3 {
		fail("default: got %d events, want 3", len(events))
	}

	// Above the bound the route answers 400 and streams nothing.
	resp2, err := client.Get(appBase + "/ticks?count=11")
	if err != nil {
		fail("count=11: %v", err)
	}
	body, _ := io.ReadAll(resp2.Body)
	_ = resp2.Body.Close()
	if resp2.StatusCode != http.StatusBadRequest {
		fail("count=11: got status %d, want 400", resp2.StatusCode)
	}
	if want := `{"error":"count must be 1..10"}`; strings.TrimSpace(string(body)) != want {
		fail("count=11: got body %s, want %s", body, want)
	}

	// The marker check.sh greps: a green exit alone would also cover a process
	// that shut down before the assertions ran.
	fmt.Println("SMOKE OK")
}

// readEvents performs one request, reads the body to EOF — which only happens
// when the server ends the stream — and parses the data lines as ticks. It
// also returns how long after the request the first event arrived. The
// client's timeout is what turns a stream that never ends into a failure.
func readEvents(url string) (*http.Response, []tick, time.Duration) {
	start := time.Now()
	resp, err := client.Get(url)
	if err != nil {
		fail("request %s: %v", url, err)
	}
	defer resp.Body.Close()
	var (
		events     []tick
		firstAfter = time.Duration(-1)
	)
	sc := bufio.NewScanner(resp.Body)
	for sc.Scan() {
		line := sc.Text()
		data, ok := strings.CutPrefix(line, "data:")
		if !ok {
			continue
		}
		if firstAfter < 0 {
			firstAfter = time.Since(start)
		}
		var t tick
		if err := json.Unmarshal([]byte(strings.TrimSpace(data)), &t); err != nil {
			fail("event %q is not a tick: %v", line, err)
		}
		events = append(events, t)
	}
	if err := sc.Err(); err != nil {
		fail("read %s: the stream did not end cleanly: %v", url, err)
	}
	return resp, events, firstAfter
}

// client dials loopback directly (no proxy) and gives up on a stream that
// never ends.
var client = &http.Client{Transport: &http.Transport{Proxy: nil}, Timeout: 10 * time.Second}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "FAIL: "+format+"\n", args...)
	os.Exit(1)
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
