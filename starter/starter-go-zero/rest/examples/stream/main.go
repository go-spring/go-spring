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

// Command examples/stream serves three server-sent events through the standard
// http.Flusher. Streaming needs no starter feature: the RegisterFunc owns the
// route, and go-zero's native timeout handler already bypasses requests with
// Accept: text/event-stream, so the configured Timeout does not cut the stream.
//
// The app reads the events as they arrive, asserts the order and that they were
// flushed one by one rather than buffered until the handler returned, then
// exits non-zero on failure.
package main

import (
	"bufio"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/zeromicro/go-zero/rest"
	"go-spring.org/spring/gs"
	StarterGoZeroREST "go-spring.org/starter-go-zero/rest"
)

const addr = "127.0.0.1:8888"

func init() {
	gs.Provide(func() StarterGoZeroREST.RegisterFunc {
		return func(_ string, s *rest.Server) error {
			s.AddRoute(rest.Route{Method: http.MethodGet, Path: "/events", Handler: events})
			return nil
		}
	}).Caller(1)
}

// events writes three SSE events, flushing after each.
func events(w http.ResponseWriter, _ *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")

	for i := 1; i <= 3; i++ {
		if _, err := fmt.Fprintf(w, "data: event-%d\n\n", i); err != nil {
			return
		}
		flusher.Flush()
		if i < 3 {
			time.Sleep(100 * time.Millisecond)
		}
	}
}

func main() {
	gs.RunSmoke(func() {
		waitForServer()
		runTest()
		fmt.Println("SMOKE OK")
	}, "curl -N -H 'Accept: text/event-stream' http://127.0.0.1:8888/events")
}

func runTest() {
	req, err := http.NewRequest(http.MethodGet, "http://"+addr+"/events", nil)
	if err != nil {
		fail("build request: %v", err)
	}
	// The native timeout handler bypasses SSE only when this header is set,
	// exactly as go-zero's own TimeoutHandler documents.
	req.Header.Set("Accept", "text/event-stream")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		fail("request /events: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		fail("/events: got status %d (%s)", resp.StatusCode, body)
	}

	var payloads []string
	var stamps []time.Time
	scanner := bufio.NewScanner(resp.Body)
	for scanner.Scan() {
		line := scanner.Text()
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		payloads = append(payloads, strings.TrimPrefix(line, "data: "))
		stamps = append(stamps, time.Now())
	}
	if err := scanner.Err(); err != nil {
		fail("read stream: %v", err)
	}

	if len(payloads) != 3 {
		fail("events: got %d, want 3 (%v)", len(payloads), payloads)
	}
	for i, want := range []string{"event-1", "event-2", "event-3"} {
		if payloads[i] != want {
			fail("events: payload %d is %q, want %q", i, payloads[i], want)
		}
	}
	// The server sleeps 100ms between events. If the whole body had been
	// buffered, the three arrivals would be ~instantaneous; a spread proves the
	// flushes reached the client.
	if spread := stamps[2].Sub(stamps[0]); spread < 150*time.Millisecond {
		fail("events arrived within %s; the stream was buffered", spread)
	} else {
		fmt.Printf("events arrived in order over %s: %v\n", spread.Round(time.Millisecond), payloads)
	}
}

func waitForServer() {
	deadline := time.Now().Add(8 * time.Second)
	for {
		conn, err := http.Get("http://" + addr + "/events")
		if err == nil {
			_ = conn.Body.Close()
			if conn.StatusCode == http.StatusOK {
				return
			}
		}
		if time.Now().After(deadline) {
			fail("server did not become ready: %v", err)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "FAIL: "+format+"\n", args...)
	os.Exit(1)
}

// init sets the working directory to this source file's directory, so relative
// config loading works from any cwd.
func init() {
	var execDir string
	_, filename, _, ok := runtime.Caller(0)
	if ok {
		execDir = filepath.Dir(filename)
	}
	if err := os.Chdir(execDir); err != nil {
		panic(err)
	}
}
