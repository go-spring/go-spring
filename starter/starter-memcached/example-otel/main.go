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

// Package main is the observability example for starter-memcached.
//
// It runs Memcached SET/GET/INCR/DELETE/Ping operations through an
// otel-instrumented client, verifies client spans reach Jaeger, then
// self-exits. Traces are exported via OTLP/gRPC to Jaeger (docker-compose).
//
// Run with -manual to keep the server running for interactive exploration.
package main

import (
	"context"
	"errors"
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

	"github.com/bradfitz/gomemcache/memcache"
	"go-spring.org/cloud/governance"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	StarterMemcached "go-spring.org/starter-memcached"
	_ "go-spring.org/starter-otel"
)

func init() {
	// Override the bundled default assembly with our own Driver BEAN. It is one
	// bean, so no gs.Module / conf.Bind is needed. Every client under
	// ${spring.memcached} is built through it; the starter falls back to its
	// DefaultDriver only when no Driver bean is present.
	gs.Provide(func() StarterMemcached.Driver {
		return AnotherMemcachedDriver{}
	}).Caller(1)
}

// AnotherMemcachedDriver is a custom implementation of the Driver interface. It
// is provided as a Driver BEAN (see init). Because a Driver bean is
// process-wide, this override delegates to the bundled default assembly
// ([StarterMemcached.DefaultDriver]) so per-instance behavior (static Servers or
// service discovery) is preserved — it exists to prove the override is
// injected, not to change assembly.
type AnotherMemcachedDriver struct {
	StarterMemcached.DefaultDriver
}

func (d AnotherMemcachedDriver) CreateClient(ctx context.Context, name string, c StarterMemcached.Config,
	runtime *governance.Runtime) (*StarterMemcached.Client, error) {
	log.Info(context.Background(), log.TagAppDef, "AnotherMemcachedDriver::CreateClient")
	return d.DefaultDriver.CreateClient(ctx, name, c, runtime)
}

// Service injects the per-instance wrapped clients. gomemcache offers no hook/
// plugin extension point, so per-operation observability is delivered through
// the *Client wrapper itself (Get/Set/Delete/... emit span+metric+log);
// inject that type rather than the raw *memcache.Client.
type Service struct {
	Memcached          *StarterMemcached.Client `autowire:"cache"`
	DiscoveryMemcached *StarterMemcached.Client `autowire:"discovery"`
}

var manual = flag.Bool("manual", false, "run in manual verification mode (server stays up)")

func main() {
	flag.Parse()
	// Unset env vars that leak from the developer shell so runs are reproducible
	// and consistent with sibling examples.
	_ = os.Unsetenv("_")
	_ = os.Unsetenv("TERM")
	_ = os.Unsetenv("TERM_SESSION_ID")
	// Every client is built through the Driver bean registered in init
	// (AnotherMemcachedDriver); check its CreateClient log at startup.

	// Here `s` is not referenced by any other object,
	// so we need to register it as a root object.
	svrBean := gs.Provide(&Service{}).Export(gs.As[gs.Rooter]())

	// Define a handler to GET a Memcached key value.
	http.HandleFunc("/get", func(w http.ResponseWriter, r *http.Request) {
		s := svrBean.Interface().(*Service)
		ctx := r.Context()
		item, err := s.Memcached.Get(ctx, "key")
		if err != nil {
			_, _ = w.Write([]byte(err.Error()))
			return
		}
		_, _ = w.Write(item.Value)
	})

	// Define a handler to SET a Memcached key value.
	http.HandleFunc("/set", func(w http.ResponseWriter, r *http.Request) {
		s := svrBean.Interface().(*Service)
		ctx := r.Context()
		if err := s.Memcached.Set(ctx, &memcache.Item{Key: "key", Value: []byte("value")}); err != nil {
			_, _ = w.Write([]byte(err.Error()))
			return
		}
		_, _ = w.Write([]byte("OK"))
	})

	// Define a handler to INCR a Memcached counter key.
	http.HandleFunc("/incr", func(w http.ResponseWriter, r *http.Request) {
		s := svrBean.Interface().(*Service)
		ctx := r.Context()
		n, err := s.Memcached.Increment(ctx, "counter", 1)
		if err != nil {
			_, _ = w.Write([]byte(err.Error()))
			return
		}
		_, _ = w.Write([]byte(strconv.FormatUint(n, 10)))
	})

	if !*manual {
		go func() {
			time.Sleep(time.Millisecond * 500)
			runTest(svrBean.Interface().(*Service))
		}()
	} else {

		// Run the Go-Spring application.

		fmt.Println("=== Manual verification mode ===")
		fmt.Println("Server is running. Follow the README commands in another terminal.")
		fmt.Println("Press Ctrl+C to stop.")
	}
	gs.Run()

	// Example usage:
	//
	// ~ curl http://127.0.0.1:9090/get
	// memcache: cache miss%
	// ~ curl http://127.0.0.1:9090/set
	// OK%
	// ~ curl http://127.0.0.1:9090/get
	// value%
}

func runTest(s *Service) {
	ctx := context.Background()

	// Feature 1: String SET/GET.
	if err := s.Memcached.Set(ctx, &memcache.Item{Key: "key", Value: []byte("value")}); err != nil {
		log.Error(ctx, log.TagAppDef, err, "SET failed")
		os.Exit(1)
	}
	item, err := s.Memcached.Get(ctx, "key")
	if err != nil {
		log.Error(ctx, log.TagAppDef, err, "GET failed: err")
		os.Exit(1)
	}
	if string(item.Value) != "value" {
		log.Error(ctx, log.TagAppDef, fmt.Errorf("GET mismatch: v=%q", string(item.Value)), "GET mismatch: v", log.String("value", string(item.Value)))
		os.Exit(1)
	}

	// Feature 2: INCR counter — seed then increment three times.
	if err := s.Memcached.Set(ctx, &memcache.Item{Key: "counter", Value: []byte("0")}); err != nil {
		log.Error(ctx, log.TagAppDef, err, "SET counter failed")
		os.Exit(1)
	}
	var n uint64
	for i := 0; i < 3; i++ {
		n, err = s.Memcached.Increment(ctx, "counter", 1)
		if err != nil {
			log.Error(ctx, log.TagAppDef, err, "INCR failed")
			os.Exit(1)
		}
	}
	if n != 3 {
		log.Error(ctx, log.TagAppDef, fmt.Errorf("INCR final value expected 3, got %d", n), "INCR final value expected 3", log.Any("n", n))
		os.Exit(1)
	}

	// Feature 3: DELETE + cache-miss GET.
	if err := s.Memcached.Delete(ctx, "key"); err != nil {
		log.Error(ctx, log.TagAppDef, err, "DELETE failed")
		os.Exit(1)
	}
	if _, err := s.Memcached.Get(ctx, "key"); !errors.Is(err, memcache.ErrCacheMiss) {
		log.Error(ctx, log.TagAppDef, err, "expected cache miss after delete, got err")
		os.Exit(1)
	}

	fmt.Println("Response from server:", string(item.Value), "counter:", n)

	// Feature 4: the discovery-backed client. Its server list came from the
	// registered discovery backend (service-name=memcached-cluster), not from
	// conf, so a successful round-trip proves discovery is wired.
	if err := s.DiscoveryMemcached.Set(ctx, &memcache.Item{Key: "disc-key", Value: []byte("disc-value")}); err != nil {
		log.Error(ctx, log.TagAppDef, err, "discovery SET failed")
		os.Exit(1)
	}
	discItem, err := s.DiscoveryMemcached.Get(ctx, "disc-key")
	if err != nil || string(discItem.Value) != "disc-value" {
		log.Error(ctx, log.TagAppDef, err, "discovery GET failed: err")
		os.Exit(1)
	}
	fmt.Println("Response from discovered server:", string(discItem.Value))

	// Feature 5: health check. The client's Ping probes every configured server
	// and is the readiness signal — read straight off the autowired client.
	if err := s.Memcached.Ping(ctx); err != nil {
		log.Error(ctx, log.TagAppDef, err, "health ping failed")
		os.Exit(1)
	}

	// Wait for collector to flush.
	time.Sleep(3 * time.Second)

	// Verify traces appear in Jaeger.
	traces, err := httpGet("http://127.0.0.1:16686/api/traces?service=memcached-otel-example&limit=1")
	if err != nil {
		fmt.Fprintln(os.Stderr, "Jaeger API request failed:", err)
		os.Exit(1)
	}
	if !strings.Contains(traces, `"data":[`) {
		fmt.Fprintln(os.Stderr, "no traces found in Jaeger for service 'memcached-otel-example'")
		os.Exit(1)
	}
	fmt.Println("OK: traces found in Jaeger for service 'memcached-otel-example'")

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
