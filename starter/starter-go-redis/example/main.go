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

	gredis "go-spring.org/cloud/redis"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
)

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
	// Every go-redis instance is assembled through the starter's DefaultDriver
	// (no company Driver bean is provided here). To customize assembly, provide a
	// Driver bean whose constructor returns StarterGoRedis.Driver.

	// Here `s` is not referenced by any other object,
	// so we need to register it as a root object.
	svrBean := gs.Provide(&Service{}).Export(gs.As[gs.Rooter]())

	// Define a handler to GET a Redis key value.
	http.HandleFunc("/get", func(w http.ResponseWriter, r *http.Request) {
		s := svrBean.Interface().(*Service)
		str, err := redisString(s.Redis.NewCommand("GET", "key").Result(r.Context()))
		if err != nil {
			_, _ = w.Write([]byte(err.Error()))
			return
		}
		_, _ = w.Write([]byte(str))
	})

	// Define a handler to SET a Redis key value.
	http.HandleFunc("/set", func(w http.ResponseWriter, r *http.Request) {
		s := svrBean.Interface().(*Service)
		reply, err := s.Redis.NewCommand("SET", "key", "value").Result(r.Context())
		if err != nil {
			_, _ = w.Write([]byte(err.Error()))
			return
		}
		_, _ = w.Write([]byte(fmt.Sprintf("%v", reply)))
	})

	// Define a handler to INCR a Redis counter key.
	http.HandleFunc("/incr", func(w http.ResponseWriter, r *http.Request) {
		s := svrBean.Interface().(*Service)
		n, err := redisInt64(s.Redis.NewCommand("INCR", "counter").Result(r.Context()))
		if err != nil {
			_, _ = w.Write([]byte(err.Error()))
			return
		}
		_, _ = w.Write([]byte(strconv.FormatInt(n, 10)))
	})

	// Define a handler to inspect a key's TTL.
	http.HandleFunc("/ttl", func(w http.ResponseWriter, r *http.Request) {
		s := svrBean.Interface().(*Service)
		d, err := redisTTL(s.Redis.NewCommand("TTL", "key").Result(r.Context()))
		if err != nil {
			_, _ = w.Write([]byte(err.Error()))
			return
		}
		_, _ = w.Write([]byte(d.String()))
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
	// redis: nil%
	// ~ curl http://127.0.0.1:9090/set
	// OK%
	// ~ curl http://127.0.0.1:9090/get
	// value%
}

func runTest(s *Service) {
	ctx := context.Background()

	// Feature 1: String SET/GET.
	if _, err := s.Redis.NewCommand("SET", "key", "value").Result(ctx); err != nil {
		log.Error(ctx, log.TagAppDef, err, "SET failed")
		os.Exit(1)
	}
	v, err := redisString(s.Redis.NewCommand("GET", "key").Result(ctx))
	if err != nil || v != "value" {
		log.Error(ctx, log.TagAppDef, err, "GET failed: v", log.String("v", v))
		os.Exit(1)
	}

	// Feature 2: INCR counter — reset then increment three times.
	if _, err := s.Redis.NewCommand("DEL", "counter").Result(ctx); err != nil {
		log.Error(ctx, log.TagAppDef, err, "DEL counter failed")
		os.Exit(1)
	}
	var n int64
	for i := 0; i < 3; i++ {
		n, err = redisInt64(s.Redis.NewCommand("INCR", "counter").Result(ctx))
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
	if _, err := s.Redis.NewCommand("SET", "ttl-key", "ttl-value").Result(ctx); err != nil {
		log.Error(ctx, log.TagAppDef, err, "SET ttl-key failed")
		os.Exit(1)
	}
	if _, err := s.Redis.NewCommand("EXPIRE", "ttl-key", int64(30*time.Second/time.Second)).Result(ctx); err != nil {
		log.Error(ctx, log.TagAppDef, err, "EXPIRE failed")
		os.Exit(1)
	}
	ttl, err := redisTTL(s.Redis.NewCommand("TTL", "ttl-key").Result(ctx))
	if err != nil || ttl <= 0 || ttl > 30*time.Second {
		log.Error(ctx, log.TagAppDef, err, "TTL out of range: ttl", log.Any("ttl", ttl))
		os.Exit(1)
	}

	fmt.Println("Response from server:", v, "counter:", n, "ttl:", ttl)

	// Feature 4: the discovery-backed client. Its address came from the
	// registered discovery backend (service-name=redis-cluster), not from
	// conf's dummy addr, so a successful round-trip proves discovery is wired.
	if _, err := s.DiscoveryRedis.NewCommand("SET", "disc-key", "disc-value").Result(ctx); err != nil {
		log.Error(ctx, log.TagAppDef, err, "discovery SET failed")
		os.Exit(1)
	}
	dv, err := redisString(s.DiscoveryRedis.NewCommand("GET", "disc-key").Result(ctx))
	if err != nil || dv != "disc-value" {
		log.Error(ctx, log.TagAppDef, err, "discovery GET failed: v", log.String("dv", dv))
		os.Exit(1)
	}
	fmt.Println("Response from discovered server:", dv)

	// Feature 5: health check + pool monitoring. The go-redis client exposes
	// Ping for readiness probes and PoolStats() for runtime connection-pool
	// monitoring — no starter wrapper needed, they are read straight off the
	// autowired client.
	if err := pingErr(s.Redis.NewCommand("PING").Result(ctx)); err != nil {
		log.Error(ctx, log.TagAppDef, err, "health ping failed")
		os.Exit(1)
	}
	fmt.Println("pool stats live on the client (see Client.Stats)")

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

// redisString/redisInt64/redisTTL/pingErr adapt the family-floor DoContext
// replies for this demo.
func redisString(v any, err error) (string, error) {
	if err != nil {
		return "", err
	}
	s, _ := v.(string)
	return s, nil
}

func redisInt64(v any, err error) (int64, error) {
	if err != nil {
		return 0, err
	}
	n, _ := v.(int64)
	return n, nil
}

func redisTTL(v any, err error) (time.Duration, error) {
	if err != nil {
		return 0, err
	}
	n, _ := v.(int64)
	return time.Duration(n) * time.Second, nil
}

func pingErr(_ any, err error) error { return err }
