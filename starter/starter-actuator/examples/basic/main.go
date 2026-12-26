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

package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"go-spring.org/cloud/actuator/health"
	"go-spring.org/cloud/actuator/refresh"
	"go-spring.org/cloud/smoke"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/starter"
	_ "go-spring.org/starter-actuator"
	"go-spring.org/stdlib/errutil"
)

// depDown toggles the demo dependency's health so runTest can observe both the
// UP and DOWN probe paths.
var depDown atomic.Bool

// dep stands in for a real dependency's health check (a database pool, a
// cache client, ...). Any bean exported as health.Indicator is folded into
// the actuator's /readiness aggregate with no extra wiring; here we register
// one so the smoke test can observe both the UP and DOWN paths.
var dep = &health.Indicator{
	Name: "demo:dependency",
	Probe: func(ctx context.Context) error {
		if depDown.Load() {
			return errutil.Explain(nil, "dependency unavailable")
		}
		return nil
	},
}

func init() {
	// Contribute the indicator to the actuator. Because the actuator collects
	// every bean exported as health.Indicator, this is the whole integration —
	// no import of the actuator package and no per-component registration API.
	gs.Provide(dep)

	// Contribute one dynamically refreshed item so /refresh has an entry to
	// report. A real starter registers its own refresh.Reporter the same way.
	gs.Provide(func() refresh.Reporter {
		return refresh.ReporterFunc(func() []refresh.Report {
			return []refresh.Report{{
				Item:    "demo",
				Source:  "demo:item",
				Version: "v1",
				State:   refresh.StateReady,
				At:      time.Now(),
			}}
		})
	})

	// Declare a component so /components has an entry to report. A real
	// starter declares its own; here the demo dependency stands in.
	starter.Component("demo-dependency",
		starter.Kind("demo"),
		starter.ConfigSchema(&starter.Schema{
			Type:        "object",
			Description: "demo dependency used by the actuator smoke test",
		}),
	)
}

func main() {
	smoke.Run(runTest, "the actuator serves on :9370 by default: curl http://127.0.0.1:9370/health")
}

// runTest asserts the endpoints behave as documented: /health is always UP,
// /readiness reflects the aggregated indicator (UP, then DOWN once the
// dependency is toggled, then UP again), /startup reports readiness completion,
// and /info returns build metadata. It then triggers a graceful shutdown and
// asserts the drain sequence flips /readiness and /healthz to OUT_OF_SERVICE
// stays up. It exits non-zero on any failure.
//
// The parameter is what the self-test is given: the actuator's address and the
// bearer token guarding its management port.
func runTest(ctx context.Context, ts *struct {
	Addr  string `value:"${spring.actuator.addr}"`
	Token string `value:"${spring.actuator.token}"`
}) {
	base := "http://" + ts.Addr
	token := ts.Token

	// The management port is guarded by a bearer token: without the header
	// every endpoint answers 401, including the probes.
	smoke.Get(base + "/health").AssertStatus(http.StatusUnauthorized)
	fmt.Println("auth 401 without token OK")

	// Liveness is up as soon as the process serves.
	mustStatus(token, base+"/health", http.StatusOK)
	fmt.Println("health OK")

	// The app has reported readiness and the dependency is healthy -> 200.
	mustStatus(token, base+"/readiness", http.StatusOK)
	fmt.Println("readiness UP")

	// Startup has completed (readiness barrier crossed) -> 200.
	mustStatus(token, base+"/startup", http.StatusOK)
	fmt.Println("startup OK")

	// Build info is served.
	mustStatus(token, base+"/info", http.StatusOK)
	fmt.Println("info OK")

	// The component catalog lists the starters' Component declarations.
	mustStatus(token, base+"/components", http.StatusOK)
	mustBodyContains(token, base+"/components", `"name":"demo-dependency"`)
	fmt.Println("components OK")

	// The governance report is served even when no governance root is linked.
	mustStatus(token, base+"/governance", http.StatusOK)
	mustBodyContains(token, base+"/governance", `"roots"`)
	fmt.Println("governance OK")

	// The refresh report lists every contributed refresh.Reporter item.
	mustStatus(token, base+"/refresh", http.StatusOK)
	mustBodyContains(token, base+"/refresh", `"item":"demo"`)
	fmt.Println("refresh OK")

	// The z-suffixed canonical probe paths behave like their legacy aliases.
	mustStatus(token, base+"/healthz", http.StatusOK)
	mustStatus(token, base+"/readyz", http.StatusOK)
	mustStatus(token, base+"/startupz", http.StatusOK)
	fmt.Println("healthz/readyz/startupz OK")

	// Toggle the dependency down; readiness must now fail with 503 while
	// liveness stays up (a degraded dependency must not trip liveness).
	depDown.Store(true)
	mustStatus(token, base+"/readiness", http.StatusServiceUnavailable)
	mustStatus(token, base+"/health", http.StatusOK)
	fmt.Println("readiness DOWN when dependency down, health still UP")

	// Restore the dependency so the subsequent 503 is attributable to draining,
	// not to the indicator.
	depDown.Store(false)
	mustStatus(token, base+"/readiness", http.StatusOK)

	// Trigger graceful shutdown. The server flips readiness (and liveness) to
	// OUT_OF_SERVICE and finishes its own drain before stopping. Poll until
	// /readiness reports 503 and /health reports 503 too, telling every poller
	// this instance is going away before it stops serving.
	syscall.Kill(os.Getpid(), syscall.SIGTERM)

	smoke.Until(func() bool {
		return statusOf(token, base+"/readiness") == http.StatusServiceUnavailable
	}, 1500*time.Millisecond, "readiness to report OUT_OF_SERVICE during drain")
	mustStatus(token, base+"/health", http.StatusServiceUnavailable)
	fmt.Println("readiness and health OUT_OF_SERVICE during drain")
}

// authedGet issues a GET against url with the actuator bearer token; see
// smoke.Get for the failure behavior.
func authedGet(token, url string) smoke.Resp {
	req, _ := http.NewRequest(http.MethodGet, url, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	return smoke.Do(req)
}

// statusOf returns the HTTP status code for an authenticated GET of url, or -1
// on error (for example once the server has stopped serving at the end of the
// drain window).
func statusOf(token, url string) int {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return -1
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return -1
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	return resp.StatusCode
}

// mustBodyContains fetches url with the bearer token and ends the process
// unless the response is 200 and its body contains want.
func mustBodyContains(token, url, want string) {
	r := authedGet(token, url).AssertStatus(http.StatusOK)
	if !strings.Contains(r.Body, want) {
		smoke.Fail("unexpected body for %s: body %s", url, r.Body)
	}
}

// mustStatus fetches url with the bearer token and ends the process unless the
// response status matches want.
func mustStatus(token, url string, want int) {
	authedGet(token, url).AssertStatus(want)
}
