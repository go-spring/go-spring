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

// Command example serves a server-sent-events stream with gin's native
// streaming API. GET /ticks emits N events and then ends the response. The
// starter only owns the listener, whose write timeout bounds the whole
// response, so a long-lived stream raises it on its own instance. The app
// self-asserts the stream and exits non-zero on failure.
package main

import (
	"bufio"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"go-spring.org/spring/gs"
	StarterGin "go-spring.org/starter-gin"
)

const (
	tickDefault = 3
	tickMax     = 10
	tickEvery   = 50 * time.Millisecond
)

func init() {
	gs.Provide(func() StarterGin.RegisterFunc {
		return func(_ string, s *StarterGin.Server) error {
			s.Engine().GET("/ticks", func(c *gin.Context) {
				count, ok := tickCount(c)
				if !ok {
					return
				}
				// c.Stream writes the SSE headers, then calls the function
				// until it returns false. Each event is flushed, so the
				// client sees it as it is produced rather than with the rest
				// of the response.
				c.Stream(func(w io.Writer) bool {
					for i := 0; i < count; i++ {
						c.SSEvent("tick", gin.H{"seq": i, "tick": fmt.Sprintf("tick-%d", i)})
						// A blank line terminates the event in the wire format.
						_, _ = w.Write([]byte("\n"))
						c.Writer.Flush()
						if i < count-1 {
							time.Sleep(tickEvery)
						}
					}
					return false
				})
			})
			return nil
		}
	}).Caller(1)
}

// tickCount reads ?count=, defaulting to tickDefault. Out-of-range values are
// answered with 400 and reported as not ok.
func tickCount(c *gin.Context) (int, bool) {
	raw := c.Query("count")
	if raw == "" {
		return tickDefault, true
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 || n > tickMax {
		c.JSON(http.StatusBadRequest, gin.H{"error": "count must be 1.." + strconv.Itoa(tickMax)})
		return 0, false
	}
	return n, true
}

func main() {
	gs.RunSmoke(func() {
		time.Sleep(500 * time.Millisecond)
		runTest()
	}, "curl -i 'http://127.0.0.1:8034/ticks?count=3'")
}

const appBase = "http://127.0.0.1:8034"

// runTest reads the stream as a client would and asserts its shape; fail
// exits non-zero.
func runTest() {
	// Explicit count: exactly that many events, in order, then EOF.
	resp, events, firstAfter := stream("/ticks?count=5")
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		fail("Content-Type: got %q, want text/event-stream", ct)
	}
	// Flushed per event: the first event arrives long before the stream's
	// last one (5 events, 50ms apart, take at least 200ms to finish).
	if firstAfter >= 4*tickEvery {
		fail("first event arrived after %s; events are not flushed as they are produced", firstAfter)
	}
	if len(events) != 5 {
		fail("count=5: got %d events, want 5: %q", len(events), events)
	}
	for i, e := range events {
		assertEqual(e, fmt.Sprintf(`{"seq":%d,"tick":"tick-%d"}`, i, i), fmt.Sprintf("event %d", i))
	}
	fmt.Printf("stream: 5 events in order, first arrived after %s\n", firstAfter.Round(time.Millisecond))

	// Default count.
	_, events, _ = stream("/ticks")
	assertEqual(fmt.Sprint(len(events)), "3", "default count")

	// Out of range → 400, before any event is written.
	resp, body := plain("/ticks?count=11")
	assertStatus(resp, http.StatusBadRequest, "count=11")
	assertEqual(strings.TrimSpace(body), `{"error":"count must be 1..10"}`, "count=11 body")

	// The marker check.sh greps: a green exit alone would also cover a process
	// that shut down before the assertions ran.
	fmt.Println("SMOKE OK")
}

// stream GETs url with a client that gives up after 10s, so a stream that
// never ends fails instead of hanging. It returns the response, the data lines
// of the SSE events it read until EOF, and how long after the request the
// first event arrived.
func stream(path string) (*http.Response, []string, time.Duration) {
	client := &http.Client{Timeout: 10 * time.Second}
	start := time.Now()
	resp, err := client.Get(appBase + path) //nolint:gosec // the example dials its own server
	if err != nil {
		fail("GET %s: %v", path, err)
	}
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		fail("GET %s: got status %d, want 200: %s", path, resp.StatusCode, body)
	}
	var events []string
	var firstAfter time.Duration
	sc := bufio.NewScanner(resp.Body)
	for sc.Scan() {
		// Both "data:x" and "data: x" are valid on the wire.
		if line, ok := strings.CutPrefix(sc.Text(), "data:"); ok {
			if len(events) == 0 {
				firstAfter = time.Since(start)
			}
			events = append(events, strings.TrimPrefix(line, " "))
		}
	}
	// Scan returns false at EOF; a read error means the stream broke.
	if err := sc.Err(); err != nil {
		fail("GET %s: stream ended with %v", path, err)
	}
	_ = resp.Body.Close()
	return resp, events, firstAfter
}

func plain(path string) (*http.Response, string) {
	resp, err := http.Get(appBase + path) //nolint:gosec // the example dials its own server
	if err != nil {
		fail("GET %s: %v", path, err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	return resp, string(body)
}

func assertStatus(resp *http.Response, want int, what string) {
	if resp.StatusCode != want {
		fail("%s: got status %d, want %d", what, resp.StatusCode, want)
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
