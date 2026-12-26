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

// Package main is starter-redigo's driver example: a custom Driver bean
// selected by the entry's ${driver} key is fed from config-file input and
// builds the pool without touching any other instance.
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
	smoke.Run(runTest, "the driver smoke runs once on startup and exits.")
}

func runTest(ctx context.Context, ts *struct {
	Service *Service `autowire:""`
}) {
	c := ts.Service.Redis
	defer c.Close()
	if _, err := c.NewCommand("PING").Result(ctx); err != nil {
		smoke.Fail("PING: %v", err)
	}
	if _, err := redis.String(c.NewCommand("SET", "driver-key", "driver-value").Result(ctx)); err != nil {
		smoke.Fail("SET: %v", err)
	}
	v, err := redis.String(c.NewCommand("GET", "driver-key").Result(ctx))
	if err != nil || v != "driver-value" {
		smoke.Fail("GET: got=%q err=%v", v, err)
	}
	stats := c.Stats()
	fmt.Printf("Driver example OK: custom driver PING SET/GET=%q, pool active=%d idle=%d\n",
		v, stats.Active, stats.Idle)
}
