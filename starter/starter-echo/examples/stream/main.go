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
	gs.Provide(func() StarterEcho.Server { return apiServer{} }).Name("api")
}

// apiServer mounts this example's routes on a server built by NewInstance.
type apiServer struct{}

func (apiServer) Build(ctx context.Context, name string, config StarterEcho.Config, runtime *inbound.Runtime) (*StarterEcho.Instance, error) {
	s, err := StarterEcho.NewInstance(config)
	if err != nil {
		return nil, err
	}
	s.Echo.GET("/ticks", ticks)
	return s, nil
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
	smoke.Main(func() {
		smoke.WaitReady(appBase, 5*time.Second)
		runTest()
	}, "curl -i 'http://127.0.0.1:8043/ticks?count=3'")
}

const appBase = "http://127.0.0.1:8043"

// runTest reads the stream as a client would and asserts its shape; fail
// exits non-zero.
func runTest() {
	// Five requested events arrive in order, and the stream then ends.
	resp, events, firstAfter := smoke.Stream(appBase + "/ticks?count=5")
	if ct := resp.Header.Get(echo.HeaderContentType); !strings.HasPrefix(ct, mimeTextEventStream) {
		smoke.Fail("count=5: Content-Type is %q, want %s", ct, mimeTextEventStream)
	}
	if len(events) != 5 {
		smoke.Fail("count=5: got %d events, want 5: %q", len(events), events)
	}
	for i, e := range events {
		if want := fmt.Sprintf(`{"seq":%d,"tick":"tick-%d"}`, i, i); e != want {
			smoke.Fail("event %d is %q, want %s", i, e, want)
		}
	}

	// Flushed per event: the first event arrives long before the stream's
	// last one is due, so events were not buffered until the handler ended.
	if firstAfter > tickInterval*(5-1)/2 {
		smoke.Fail("first event arrived after %s; events are buffered, not flushed", firstAfter)
	}

	// The default is three events.
	_, events, _ = smoke.Stream(appBase + "/ticks")
	if len(events) != 3 {
		smoke.Fail("default: got %d events, want 3", len(events))
	}

	// Above the bound the route answers 400 and streams nothing.
	smoke.Get(appBase + "/ticks?count=11").
		AssertStatus(http.StatusBadRequest).
		AssertBody(`{"error":"count must be 1..10"}`)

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
