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
	"flag"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"syscall"
	"time"

	"github.com/gomodule/redigo/redis"
	"go-spring.org/cloud/governance"
	gredis "go-spring.org/cloud/redis"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	StarterRedigo "go-spring.org/starter-redigo"
)

func init() {
	// Override the bundled default assembly with our own Driver BEAN. It is one
	// bean, so no gs.Module / conf.Bind is needed: the constructor takes a
	// config struct whose ${spring.example.*} values the container binds straight
	// from the config file at wiring — proving a bean-supplied driver sees
	// config-file input. redigo injects this Driver into every pool, falling
	// back to its DefaultDriver only when no Driver bean is present.
	gs.Provide(func(c AppConfig) StarterRedigo.Driver {
		return AnotherRedisDriver{external: c.RedisExtra}
	}, gs.TagArg("${spring.example}")).Caller(1)
}

// AppConfig carries the example's own "company" external input, bound from the
// config file (${spring.example.*}) onto the Driver bean's constructor param.
type AppConfig struct {
	RedisExtra string `value:"${redis-extra:=none}"`
}

// AnotherRedisDriver is a custom implementation of the Driver interface. It is
// provided as a Driver BEAN (see init), overriding the starter's bundled
// DefaultDriver via gs.Export(gs.As[StarterRedigo.Driver]).
type AnotherRedisDriver struct {
	// external is company input injected from the config file.
	external string
}

func (d AnotherRedisDriver) CreateClient(ctx context.Context, c StarterRedigo.Config, runtime *governance.Runtime) (*gredis.Client, error) {
	log.Info(context.Background(), log.TagAppDef, "AnotherRedisDriver::CreateClient external", log.Any("external", d.external))
	// Delegate to the standard one-shot assembly, then the driver could
	// customize the pool via its public API (e.g. Use). center
	// carries the container's facilities, applied inside NewClient.
	return StarterRedigo.DefaultDriver{}.CreateClient(ctx, c, runtime)
}

type Service struct {
	Redis          *gredis.Client `autowire:"cache"`
	DiscoveryRedis *gredis.Client `autowire:"discovery"`
}

var manual = flag.Bool("manual", false, "run in manual verification mode (server stays up)")

func main() {
	flag.Parse()
	// Unset env vars that leak from the developer shell so runs are reproducible
	// and consistent with sibling examples.
	_ = os.Unsetenv("_")
	_ = os.Unsetenv("TERM")
	_ = os.Unsetenv("TERM_SESSION_ID")
	// Every pool is built through the Driver bean registered in init
	// (AnotherRedisDriver); check its external=%q log at startup.

	// Here `s` is not referenced by any other object,
	// so we need to register it as a root object.
	svrBean := gs.Provide(&Service{}).Export(gs.As[gs.Rooter]())

	// Define a handler to GET a Redis key value.
	http.HandleFunc("/get", func(w http.ResponseWriter, r *http.Request) {
		s := svrBean.Interface().(*Service)
		c := s.Redis
		defer func() { _ = c.Close() }()
		str, err := redis.String(c.NewCommand("GET", "key").Result(context.Background()))
		if err != nil {
			_, _ = w.Write([]byte(err.Error()))
			return
		}
		_, _ = w.Write([]byte(str))
	})

	// Define a handler to SET a Redis key value.
	http.HandleFunc("/set", func(w http.ResponseWriter, r *http.Request) {
		s := svrBean.Interface().(*Service)
		c := s.Redis
		defer func() { _ = c.Close() }()
		str, err := redis.String(c.NewCommand("SET", "key", "value").Result(context.Background()))
		if err != nil {
			_, _ = w.Write([]byte(err.Error()))
			return
		}
		_, _ = w.Write([]byte(str))
	})

	// Define a handler to INCR a Redis counter key.
	http.HandleFunc("/incr", func(w http.ResponseWriter, r *http.Request) {
		s := svrBean.Interface().(*Service)
		c := s.Redis
		defer func() { _ = c.Close() }()
		n, err := redis.Int(c.NewCommand("INCR", "counter").Result(context.Background()))
		if err != nil {
			_, _ = w.Write([]byte(err.Error()))
			return
		}
		_, _ = w.Write([]byte(strconv.Itoa(n)))
	})

	// Define a handler to inspect a key's TTL.
	http.HandleFunc("/ttl", func(w http.ResponseWriter, r *http.Request) {
		s := svrBean.Interface().(*Service)
		c := s.Redis
		defer func() { _ = c.Close() }()
		ttl, err := redis.Int(c.NewCommand("TTL", "key").Result(context.Background()))
		if err != nil {
			_, _ = w.Write([]byte(err.Error()))
			return
		}
		_, _ = w.Write([]byte(strconv.Itoa(ttl)))
	})

	if !*manual {
		go func() {
			time.Sleep(time.Millisecond * 500)
			runTest(svrBean.Interface().(*Service))
		}()
	} else {
		fmt.Println("=== Manual verification mode ===")
		fmt.Println("Server is running. Follow the README commands in another terminal.")
		fmt.Println("Press Ctrl+C to stop.")
	}

	// Run the Go-Spring application.
	gs.Run()

	// Example usage:
	//
	// ~ curl http://127.0.0.1:9090/get
	// redigo: nil returned%
	// ~ curl http://127.0.0.1:9090/set
	// OK%
	// ~ curl http://127.0.0.1:9090/get
	// value%
}

func runTest(s *Service) {
	ctx := context.Background()
	c := s.Redis
	defer func() { _ = c.Close() }()

	// Feature 1: String SET/GET.
	if _, err := redis.String(c.NewCommand("SET", "key", "value").Result(context.Background())); err != nil {
		log.Error(ctx, log.TagAppDef, err, "SET failed")
		os.Exit(1)
	}
	v, err := redis.String(c.NewCommand("GET", "key").Result(context.Background()))
	if err != nil || v != "value" {
		log.Error(ctx, log.TagAppDef, err, "GET failed: v", log.String("v", v))
		os.Exit(1)
	}

	// Feature 2: INCR counter — reset then increment three times.
	if _, err := c.NewCommand("DEL", "counter").Result(context.Background()); err != nil {
		log.Error(ctx, log.TagAppDef, err, "DEL counter failed")
		os.Exit(1)
	}
	var n int
	for i := 0; i < 3; i++ {
		n, err = redis.Int(c.NewCommand("INCR", "counter").Result(context.Background()))
		if err != nil {
			log.Error(ctx, log.TagAppDef, err, "INCR failed")
			os.Exit(1)
		}
	}
	if n != 3 {
		log.Error(ctx, log.TagAppDef, fmt.Errorf("INCR final value expected 3, got %d", n), "INCR final value expected 3", log.Int("n", n))
		os.Exit(1)
	}

	// Feature 3: EXPIRE + TTL.
	if _, err := redis.String(c.NewCommand("SET", "ttl-key", "ttl-value").Result(context.Background())); err != nil {
		log.Error(ctx, log.TagAppDef, err, "SET ttl-key failed")
		os.Exit(1)
	}
	if _, err := c.NewCommand("EXPIRE", "ttl-key", 30).Result(context.Background()); err != nil {
		log.Error(ctx, log.TagAppDef, err, "EXPIRE failed")
		os.Exit(1)
	}
	ttl, err := redis.Int(c.NewCommand("TTL", "ttl-key").Result(context.Background()))
	if err != nil || ttl <= 0 || ttl > 30 {
		log.Error(ctx, log.TagAppDef, err, "TTL out of range: ttl", log.Any("ttl", ttl))
		os.Exit(1)
	}

	fmt.Println("Response from server:", v, "counter:", n, "ttl:", ttl)

	// Feature 4: the discovery-backed client. Its address came from the
	// registered discovery backend (service-name=redis-cluster), not from
	// conf's dummy addr, so a successful round-trip proves discovery is wired.
	dc := s.DiscoveryRedis
	defer func() { _ = dc.Close() }()
	if _, err := redis.String(dc.NewCommand("SET", "disc-key", "disc-value").Result(context.Background())); err != nil {
		log.Error(ctx, log.TagAppDef, err, "discovery SET failed")
		os.Exit(1)
	}
	dv, err := redis.String(dc.NewCommand("GET", "disc-key").Result(context.Background()))
	if err != nil || dv != "disc-value" {
		log.Error(ctx, log.TagAppDef, err, "discovery GET failed: v", log.String("dv", dv))
		os.Exit(1)
	}
	fmt.Println("Response from discovered server:", dv)

	// Feature 5: health check + pool monitoring. A borrowed connection answers
	// PING for readiness, and pool.Stats() exposes runtime pool counters — both
	// read straight off the autowired *Pool (the embedded
	// *redis.Pool) with no extra wiring.
	if _, err := c.NewCommand("PING").Result(context.Background()); err != nil {
		log.Error(ctx, log.TagAppDef, err, "health ping failed")
		os.Exit(1)
	}
	stats := s.Redis.Stats()
	fmt.Println("Pool stats:", "active:", stats.Active, "idle:", stats.Idle)

	// Feature 6: chunked pipeline. The cache instance caps one write at two
	// commands (max-batch-size=2), so five SETs go out as 2+2+1 consecutive
	// writes; every command must be executed exactly once, in build order.
	pl := c.Pipeline()
	keys := make([]string, 5)
	sets := make([]*gredis.CmdSet, 5)
	for i := range keys {
		keys[i] = fmt.Sprintf("batch-%d", i)
		sets[i] = pl.Set(ctx, keys[i], fmt.Sprintf("v%d", i))
	}
	if err := pl.Flush(ctx); err != nil {
		log.Error(ctx, log.TagAppDef, err, "chunked pipeline flush failed")
		os.Exit(1)
	}
	for i, st := range sets {
		if got, err := st.Result(); err != nil || got != "OK" {
			log.Error(ctx, log.TagAppDef, err, "pipeline SET failed", log.Int("i", i), log.Any("got", got))
			os.Exit(1)
		}
	}
	delArgs := make([]any, len(keys))
	for i, k := range keys {
		got, err := redis.String(c.NewCommand("GET", k).Result(ctx))
		if err != nil || got != fmt.Sprintf("v%d", i) {
			log.Error(ctx, log.TagAppDef, err, "pipeline GET out of order", log.Int("i", i), log.String("got", got))
			os.Exit(1)
		}
		delArgs[i] = k
	}
	if _, err := c.NewCommand("DEL", delArgs...).Result(ctx); err != nil {
		log.Error(ctx, log.TagAppDef, err, "pipeline cleanup failed")
		os.Exit(1)
	}
	fmt.Println("Chunked pipeline of", len(keys), "SETs executed in order")

	syscall.Kill(os.Getpid(), syscall.SIGTERM)
}

// ----------------------------------------------------------------------------
// Change working directory
// ----------------------------------------------------------------------------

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
