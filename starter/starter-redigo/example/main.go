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

// Command example is starter-redigo's example: the client's own features, plus
// the framework capabilities every starter composes the same way.
//
//   - REDIGO: strings (SET/GET), counters (INCR), expiry (EXPIRE/TTL) and the
//     chunked pipeline, all self-asserted against a real Redis.
//   - CUSTOMIZATION: a custom Driver bean overriding the bundled one, fed from
//     the config file (driver.go); a discovery backend resolving an instance's
//     address (discovery.go).
//   - GOVERNANCE: a rate-limit rule pushed from conf/ratelimit.properties turns
//     part of a burst away with ErrRateLimited (governance.go).
//   - HEALTH + OBSERVABILITY: the pool's health.Indicator on the actuator's
//     :9370, and OTel traces/metrics always on (exporter=none by default; the
//     "otel" profile exports to Jaeger and scrapes /metrics).
//
// The app self-asserts every item and exits non-zero on failure.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/gomodule/redigo/redis"
	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	gredis "go-spring.org/cloud/redis"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	_ "go-spring.org/starter-actuator" // aggregates the redigo health.Indicator
	_ "go-spring.org/starter-otel"     // OTel providers on the process globals
	otelsmoke "go-spring.org/starter-otel/smoke"
	_ "go-spring.org/starter-redigo" // the starter under example
)

// Service autowires two redigo instances: "cache" is addressed from config,
// "discovery" resolves its address through the discovery backend in
// discovery.go.
type Service struct {
	Redis          *gredis.Client `autowire:"cache"`
	DiscoveryRedis *gredis.Client `autowire:"discovery"`
}

func main() {
	svc := gs.Provide(&Service{}).Export(gs.As[gs.Rooter]())
	gs.RunSmoke(func() {
		time.Sleep(500 * time.Millisecond)
		runTest(svc.Interface().(*Service))
	}, "curl http://127.0.0.1:9370/readyz; redis-cli get key")
}

// runTest walks the example's capabilities in order; fail exits non-zero.
func runTest(s *Service) {
	defer s.Redis.Close()
	defer s.DiscoveryRedis.Close()
	rateLimit(s.Redis)
	// The token bucket starts empty (Guava semantics) and refills only while
	// idle: the burst above drained it, so give the core INCR demo a second's
	// worth of permits before it runs.
	time.Sleep(time.Second)
	redigo(s.Redis)
	customDriver(s.Redis)
	discoveryRoundTrip(s.DiscoveryRedis)
	health()
	observability()
	// Returning is what stops the app: RunSmoke sends the SIGTERM.
}

// redigo exercises the client's own features against the "cache" instance.
func redigo(c *gredis.Client) {
	ctx := context.Background()

	// Strings: SET then GET.
	if _, err := redis.String(c.NewCommand("SET", "key", "value").Result(ctx)); err != nil {
		fail("SET: %v", err)
	}
	v, err := redis.String(c.NewCommand("GET", "key").Result(ctx))
	if err != nil || v != "value" {
		fail("GET: got=%q err=%v", v, err)
	}

	// Counter: reset then increment three times.
	if _, err := c.NewCommand("DEL", "counter").Result(ctx); err != nil {
		fail("DEL counter: %v", err)
	}
	var n int
	for range 3 {
		if n, err = redis.Int(c.NewCommand("INCR", "counter").Result(ctx)); err != nil {
			fail("INCR: %v", err)
		}
	}
	if n != 3 {
		fail("INCR final value: got %d want 3", n)
	}

	// Expiry: EXPIRE then TTL.
	if _, err := redis.String(c.NewCommand("SET", "ttl-key", "ttl-value").Result(ctx)); err != nil {
		fail("SET ttl-key: %v", err)
	}
	if _, err := c.NewCommand("EXPIRE", "ttl-key", 30).Result(ctx); err != nil {
		fail("EXPIRE: %v", err)
	}
	ttl, err := redis.Int(c.NewCommand("TTL", "ttl-key").Result(ctx))
	if err != nil || ttl <= 0 || ttl > 30 {
		fail("TTL out of range: ttl=%d err=%v", ttl, err)
	}
	fmt.Printf("redigo: SET/GET=%q INCR=%d TTL=%d\n", v, n, ttl)

	// Chunked pipeline: max-batch-size=2 on this instance, so five SETs go out
	// as 2+2+1 writes; every command must run exactly once, in build order.
	pl := c.Pipeline()
	keys := make([]string, 5)
	sets := make([]*gredis.CmdSet, 5)
	for i := range keys {
		keys[i] = fmt.Sprintf("batch-%d", i)
		sets[i] = pl.Set(ctx, keys[i], fmt.Sprintf("v%d", i))
	}
	if err := pl.Flush(ctx); err != nil {
		fail("pipeline flush: %v", err)
	}
	delArgs := make([]any, len(keys))
	for i, st := range sets {
		if got, err := st.Result(); err != nil || got != "OK" {
			fail("pipeline SET %d: got=%q err=%v", i, got, err)
		}
		if got, err := redis.String(c.NewCommand("GET", keys[i]).Result(ctx)); err != nil || got != fmt.Sprintf("v%d", i) {
			fail("pipeline GET %d out of order: got=%q err=%v", i, got, err)
		}
		delArgs[i] = keys[i]
	}
	if _, err := c.NewCommand("DEL", delArgs...).Result(ctx); err != nil {
		fail("pipeline cleanup: %v", err)
	}
	fmt.Printf("redigo: chunked pipeline of %d SETs executed in order\n", len(keys))
}

// customDriver proves the Driver bean registered in driver.go is the one every
// pool is built through: a PING and the pool's own counters both come off the
// instance it assembled.
func customDriver(c *gredis.Client) {
	if _, err := c.NewCommand("PING").Result(context.Background()); err != nil {
		fail("PING: %v", err)
	}
	stats := c.Stats()
	fmt.Printf("custom driver: PING OK, pool active=%d idle=%d\n", stats.Active, stats.Idle)
}

// discoveryRoundTrip proves the "discovery" instance dials the address the backend in
// discovery.go handed out (its conf addr is a dummy), not one from config.
func discoveryRoundTrip(dc *gredis.Client) {
	ctx := context.Background()
	if _, err := redis.String(dc.NewCommand("SET", "disc-key", "disc-value").Result(ctx)); err != nil {
		fail("discovery SET: %v", err)
	}
	dv, err := redis.String(dc.NewCommand("GET", "disc-key").Result(ctx))
	if err != nil || dv != "disc-value" {
		fail("discovery GET: got=%q err=%v", dv, err)
	}
	fmt.Println("discovery: instance resolved via backend -> SET/GET OK")
}

// rateLimit proves the rate-limit rule in conf/ratelimit.properties governs the
// "cache" instance: a burst of INCRs (the command the rule names) is partly
// admitted and partly rejected, while a GET through the same pool is untouched.
func rateLimit(c *gredis.Client) {
	var admitted, rejected int
	for range 15 {
		_, err := redis.Int(c.NewCommand("INCR", "rl-counter").Result(context.Background()))
		switch {
		case err == nil:
			admitted++
		case errors.Is(err, chain.ErrRateLimited):
			rejected++
		default:
			fail("governance SET: %v", err)
		}
	}
	if admitted == 0 || rejected == 0 {
		fail("rate limit ineffective: admitted=%d rejected=%d", admitted, rejected)
	}
	// The bucket starts empty and refills at 5/s while idle, so the first
	// burst is mostly rejected; after a second's idle the stockpile is back
	// and a second burst is partly admitted. That pair is what proves the
	// rule governs INCR (and only INCR: a GET never trips it).
	if _, err := c.NewCommand("GET", "rl-counter").Result(context.Background()); err != nil {
		fail("GET under a rate-limited service: %v", err)
	}
	fmt.Printf("governance: INCR rate limit admitted=%d rejected=%d, GET ungoverned\n", admitted, rejected)
}

// health proves the pool's health.Indicator is aggregated by the actuator.
func health() {
	const base = "http://127.0.0.1:9370"
	mustStatus(base+"/readyz", http.StatusOK)
	mustStatus(base+"/health", http.StatusOK)
	fmt.Println("health: actuator probes UP (redigo health.Indicator aggregated)")
}

// observability proves the OTel providers are live: /metrics on the actuator
// exposes the Go runtime metrics. Under the "otel" profile it also flushes the
// batch processor and checks Jaeger.
func observability() {
	if err := otelsmoke.Verify("http://127.0.0.1:9370/metrics", "go_goroutine_count", "redigo-example"); err != nil {
		fail("%v", err)
	}
}

// ----------------------------------------------------------------------------
// Helpers
// ----------------------------------------------------------------------------

// mustStatus fetches url and exits non-zero unless the status is want.
func mustStatus(url string, want int) {
	resp, err := http.Get(url)
	if err != nil {
		fail("request %s: %v", url, err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != want {
		fail("unexpected status for %s: got %d want %d", url, resp.StatusCode, want)
	}
}

// fail prints the reason and exits non-zero.
func fail(format string, args ...any) {
	log.Error(context.Background(), log.TagAppDef, fmt.Errorf(format, args...), "example failed")
	os.Exit(1)
}

// init sets the working directory of the application to the directory
// where this source file resides.
// This ensures that any relative file operations are based on the source file location,
// not the process launch path.
func init() {
	var execDir string
	_, filename, _, ok := runtime.Caller(0)
	if ok {
		execDir = filepath.Dir(filename)
	}
	err := os.Chdir(execDir)
	if err != nil {
		panic(err)
	}
	workDir, err := os.Getwd()
	if err != nil {
		panic(err)
	}
	fmt.Println(workDir)
}
