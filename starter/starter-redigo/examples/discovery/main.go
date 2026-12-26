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

// Package main is starter-redigo's discovery example: the client resolves its
// address through a discovery backend instead of a configured addr.
package main

import (
	"context"
	"fmt"

	"github.com/gomodule/redigo/redis"
	gredis "go-spring.org/cloud/redis"
	"go-spring.org/cloud/smoke"
	"go-spring.org/spring/gs"
	_ "go-spring.org/starter-redigo" // turns spring.redis.discovery into a *gredis.Client
)

type Service struct {
	DiscoveryRedis *gredis.Client `autowire:"discovery"`
}

func main() {
	gs.Provide(&Service{}).As[gs.Rooter]()
	smoke.Run(runTest, "the discovery smoke runs once on startup and exits.")
}

func runTest(ctx context.Context, ts *struct {
	Service *Service `autowire:""`
}) {
	defer ts.Service.DiscoveryRedis.Close()
	discoveryRoundTrip(ctx, ts.Service.DiscoveryRedis)
}

// discoveryRoundTrip proves the "discovery" instance dials the address the
// backend in discovery.go handed out (its conf addr is a dummy), not one from
// config.
func discoveryRoundTrip(ctx context.Context, dc *gredis.Client) {
	if _, err := redis.String(dc.NewCommand("SET", "disc-key", "disc-value").Result(ctx)); err != nil {
		smoke.Fail("discovery SET: %v", err)
	}
	dv, err := redis.String(dc.NewCommand("GET", "disc-key").Result(ctx))
	if err != nil || dv != "disc-value" {
		smoke.Fail("discovery GET: got=%q err=%v", dv, err)
	}
	fmt.Println("discovery: instance resolved via backend -> SET/GET OK")
}
