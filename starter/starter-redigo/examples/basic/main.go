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

// Package main is starter-redigo's basic example: strings (SET/GET), counters
// (INCR), expiry (EXPIRE/TTL) and the chunked pipeline against Redis.
// Discovery, driver, governance and observability each live in their own
// sibling example.
package main

import (
	"context"
	"fmt"

	"github.com/gomodule/redigo/redis"
	gredis "go-spring.org/cloud/redis"
	"go-spring.org/cloud/smoke"
	"go-spring.org/spring/gs"
	_ "go-spring.org/starter-redigo" // turns spring.redis.cache into a *gredis.Client
)

type Service struct {
	Redis *gredis.Client `autowire:"cache"`
}

func main() {
	gs.Provide(&Service{}).As[gs.Rooter]()
	smoke.Run(runTest, "the redigo smoke runs once on startup and exits.")
}

func runTest(ctx context.Context, ts *struct {
	Service *Service `autowire:""`
}) {
	defer ts.Service.Redis.Close()
	redigo(ctx, ts.Service.Redis)
}

// redigo exercises the client's own features against the "cache" instance.
func redigo(ctx context.Context, c *gredis.Client) {
	// Strings: SET then GET.
	if _, err := redis.String(c.NewCommand("SET", "key", "value").Result(ctx)); err != nil {
		smoke.Fail("SET: %v", err)
	}
	v, err := redis.String(c.NewCommand("GET", "key").Result(ctx))
	if err != nil || v != "value" {
		smoke.Fail("GET: got=%q err=%v", v, err)
	}

	// Counter: reset then increment three times.
	if _, err := c.NewCommand("DEL", "counter").Result(ctx); err != nil {
		smoke.Fail("DEL counter: %v", err)
	}
	var n int
	for range 3 {
		if n, err = redis.Int(c.NewCommand("INCR", "counter").Result(ctx)); err != nil {
			smoke.Fail("INCR: %v", err)
		}
	}
	if n != 3 {
		smoke.Fail("INCR final value: got %d want 3", n)
	}

	// Expiry: EXPIRE then TTL.
	if _, err := redis.String(c.NewCommand("SET", "ttl-key", "ttl-value").Result(ctx)); err != nil {
		smoke.Fail("SET ttl-key: %v", err)
	}
	if _, err := c.NewCommand("EXPIRE", "ttl-key", 30).Result(ctx); err != nil {
		smoke.Fail("EXPIRE: %v", err)
	}
	ttl, err := redis.Int(c.NewCommand("TTL", "ttl-key").Result(ctx))
	if err != nil || ttl <= 0 || ttl > 30 {
		smoke.Fail("TTL out of range: ttl=%d err=%v", ttl, err)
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
		smoke.Fail("pipeline flush: %v", err)
	}
	delArgs := make([]any, len(keys))
	for i, st := range sets {
		if got, err := st.Result(); err != nil || got != "OK" {
			smoke.Fail("pipeline SET %d: got=%q err=%v", i, got, err)
		}
		if got, err := redis.String(c.NewCommand("GET", keys[i]).Result(ctx)); err != nil || got != fmt.Sprintf("v%d", i) {
			smoke.Fail("pipeline GET %d out of order: got=%q err=%v", i, got, err)
		}
		delArgs[i] = keys[i]
	}
	if _, err := c.NewCommand("DEL", delArgs...).Result(ctx); err != nil {
		smoke.Fail("pipeline cleanup: %v", err)
	}
	fmt.Printf("redigo: chunked pipeline of %d SETs executed in order\n", len(keys))
}
