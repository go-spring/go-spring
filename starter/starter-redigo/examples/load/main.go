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

// Package main is the load-test binary for starter-redigo. It wires a redigo
// pool (resilience + fault hot-reloadable) and drives SET/GET through the shared
// [loadtest] harness, printing throughput / latency / error breakdown. Toggle
// fault.* in conf/app.properties to "set fire" and watch the closed loop.
package main

import (
	"context"
	"flag"
	"os"
	"time"

	"github.com/gomodule/redigo/redis"
	"go-spring.org/cloud/experimental/loadtest"
	gredis "go-spring.org/cloud/redis"
	"go-spring.org/cloud/smoke"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	_ "go-spring.org/starter-redigo" // turns spring.redis.load into a *gredis.Client
)

// Service is the root bean holding the autowired pool instance "load".
type Service struct {
	Redis *gredis.Client `autowire:"load"`
}

var (
	concurrency = flag.Int("concurrency", 16, "concurrent workers")
	duration    = flag.Duration("duration", 5*time.Second, "load duration")
)

func main() {
	bean := gs.Provide(&Service{}).As[gs.Rooter]()
	smoke.Main(func() {
		time.Sleep(500 * time.Millisecond) // let gs wire + the pool dial
		runLoad(bean.Interface().(*Service))
	}, "the load runs once on startup; -concurrency and -duration set its shape.")
}

func runLoad(s *Service) {
	ctx := log.RootFields()
	op := func(ctx context.Context) error {
		c := s.Redis
		defer func() { _ = c.Close() }()
		if _, err := c.NewCommand("SET", "load", "v").Result(log.RootFields()); err != nil {
			return err
		}
		_, err := redis.String(c.NewCommand("GET", "load").Result(log.RootFields()))
		return err
	}
	loadtest.Run(ctx, loadtest.Config{Concurrency: *concurrency, Duration: *duration}, op).Print(os.Stdout)
}
