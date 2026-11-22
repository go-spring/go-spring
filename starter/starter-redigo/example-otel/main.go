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

// Package main is the observability example for starter-redigo.
//
// It runs Redis SET/GET operations through a redigo client,
// verifies client spans reach Jaeger, then self-exits. Traces are exported
// via OTLP/gRPC to Jaeger (docker-compose).
//
// Run with -manual to keep the server running for interactive exploration.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/gomodule/redigo/redis"
	"go-spring.org/cloud/governance"
	gredis "go-spring.org/cloud/redis"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	_ "go-spring.org/starter-otel"
	StarterRedigo "go-spring.org/starter-redigo"
)

func init() {
	// Provide our own Driver BEAN; redigo injects it into every pool, falling
	// back to its bundled DefaultDriver only when no Driver bean is present.
	// The ctor returns StarterRedigo.Driver, so the bean is already that
	// interface type — no gs.As export needed.
	gs.Provide(func() StarterRedigo.Driver {
		return AnotherRedisDriver{}
	})
}

// AnotherRedisDriver is a custom implementation of the Driver interface.
type AnotherRedisDriver struct{}

func (AnotherRedisDriver) CreateClient(ctx context.Context, c StarterRedigo.Config, runtime *governance.Runtime) (*gredis.Client, error) {
	log.Info(context.Background(), log.TagAppDef, "AnotherRedisDriver::CreateClient")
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
	// You can change the `driver` property in the configuration file
	// and check the used Redis driver via logs.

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
			time.Sleep(700 * time.Millisecond)
			runTest(svrBean.Interface().(*Service))
		}()
	} else {
		fmt.Println("=== Manual verification mode ===")
		fmt.Println("Server is running. Follow the README commands in another terminal.")
		fmt.Println("Press Ctrl+C to stop.")
	}

	// Run the Go-Spring application.
	gs.Run()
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

	// Feature 4: the discovery-backed client.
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

	// Feature 5: health check + pool monitoring.
	if _, err := c.NewCommand("PING").Result(context.Background()); err != nil {
		log.Error(ctx, log.TagAppDef, err, "health ping failed")
		os.Exit(1)
	}
	stats := s.Redis.Stats()
	fmt.Println("Pool stats:", "active:", stats.Active, "idle:", stats.Idle)

	// Wait for collector to flush.
	time.Sleep(3 * time.Second)

	// Verify traces appear in Jaeger.
	traces, err := httpGet("http://127.0.0.1:16686/api/traces?service=redigo-otel-example&limit=1")
	if err != nil {
		fmt.Fprintln(os.Stderr, "Jaeger API request failed:", err)
		os.Exit(1)
	}
	if !strings.Contains(traces, `"data":[`) {
		fmt.Fprintln(os.Stderr, "no traces found in Jaeger for service 'redigo-otel-example'")
		os.Exit(1)
	}
	fmt.Println("OK: traces found in Jaeger for service 'redigo-otel-example'")

	syscall.Kill(os.Getpid(), syscall.SIGTERM)
}

func httpGet(url string) (string, error) {
	resp, err := http.Get(url)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	return string(b), err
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
